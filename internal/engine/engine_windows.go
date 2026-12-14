//go:build windows

package engine

import (
	"encoding/binary"
	"fmt"
	"net"
	"os"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unsafe"

	"github.com/gamaethigethisara/split-route/internal/apps"
	"golang.org/x/sys/windows"
)

// natEntry remembers a redirected connection by the program's local port.
type natEntry struct {
	pid      uint32
	app      string
	appRule  AppRule
	hasRule  bool
	localIP  [4]byte // program's own address
	remoteIP [4]byte // where it wanted to go
	dstPort  uint16
	done     time.Time // proxy finished with it
	created  time.Time
}

type procInfo struct {
	exe  string
	name string
	rule AppRule
	has  bool
	at   time.Time
}

// Engine is the routing engine. All methods are safe to call from the UI.
type Engine struct {
	adapters func() []Adapter

	mu      sync.Mutex
	cfg     Config
	status  Status
	running bool
	netH    windows.Handle
	sockH   windows.Handle
	ln      *net.TCPListener
	proxyPt uint16
	stop    chan struct{}

	nat   sync.Map // uint16 local port -> *natEntry
	owner sync.Map // uint32 proto<<16|port -> pid
	procs sync.Map // pid -> *procInfo

	adapterSnap atomic.Value // []Adapter
	conns       sync.Map     // id -> *Conn
	limits      limits
	nextID      atomic.Uint64
	self        uint32
}

// New makes an engine; adapters lists the adapters with their IPv4 address.
func New(adapters func() []Adapter) *Engine {
	e := &Engine{adapters: adapters, self: uint32(os.Getpid())}
	e.adapterSnap.Store([]Adapter{})
	return e
}

// Status reports whether routing runs and why not.
func (e *Engine) Status() Status {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.status
}

// Apply starts, updates or stops routing for the given settings.
func (e *Engine) Apply(cfg Config) {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.cfg = cfg
	e.limits.sync(limitWants(cfg))
	e.procs.Range(func(k, _ any) bool { e.procs.Delete(k); return true }) // rules changed
	need := cfg.On && (len(cfg.Apps) > 0 || len(cfg.Sites) > 0)
	e.status.QUICOff = need && len(cfg.Sites) > 0
	switch {
	case need && !e.running:
		if err := e.start(); err != nil {
			e.status = Status{Error: err.Error()}
			return
		}
		e.status = Status{Running: true, QUICOff: len(cfg.Sites) > 0}
	case !need && e.running:
		e.stopLocked()
		e.status = Status{}
	}
}

// Stop ends routing (on exit). Connections already moved to another
// adapter keep going until they close; new ones use the normal connection.
func (e *Engine) Stop() {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.running {
		e.stopLocked()
	}
}

func (e *Engine) config() Config {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.cfg
}

func (e *Engine) start() error {
	if err := loadWinDivert(); err != nil {
		return err
	}
	ln, err := net.ListenTCP("tcp4", &net.TCPAddr{IP: net.IPv4zero, Port: 0})
	if err != nil {
		return fmt.Errorf("could not open the local proxy: %w", err)
	}
	port := uint16(ln.Addr().(*net.TCPAddr).Port)

	sockFilter := fmt.Sprintf("!loopback and (event == CONNECT or event == BIND) and processId != %d", e.self)
	sockH, err := wdOpen(sockFilter, layerSocket, 1, flagSniff|flagRecvOnly)
	if err != nil {
		ln.Close()
		return err
	}
	netFilter := "outbound and !loopback and (" +
		"(ip and tcp) or (ip and udp and udp.DstPort == 443) or " +
		"(ipv6 and tcp and tcp.Syn and !tcp.Ack) or (ipv6 and udp and udp.DstPort == 443))"
	netH, err := wdOpen(netFilter, layerNetwork, 0, 0)
	if err != nil {
		wdClose(sockH)
		ln.Close()
		return err
	}
	allowFirewall()

	e.ln, e.proxyPt, e.sockH, e.netH = ln, port, sockH, netH
	e.stop = make(chan struct{})
	e.running = true
	e.refreshAdapters()

	go e.socketLoop(sockH)
	for i := 0; i < 2; i++ {
		go e.packetLoop(netH)
	}
	go e.acceptLoop(ln)
	go e.housekeeping(e.stop)
	return nil
}

func (e *Engine) stopLocked() {
	close(e.stop)
	wdClose(e.netH)
	wdClose(e.sockH)
	e.ln.Close()
	e.running = false
}

func (e *Engine) refreshAdapters() {
	if e.adapters != nil {
		e.adapterSnap.Store(e.adapters())
	}
}

func (e *Engine) adapter(id string) (Adapter, bool) {
	for _, a := range e.adapterSnap.Load().([]Adapter) {
		if a.ID == id {
			return a, a.IP != nil
		}
	}
	return Adapter{}, false
}

func (e *Engine) housekeeping(stop chan struct{}) {
	t := time.NewTicker(2 * time.Second)
	defer t.Stop()
	n := 0
	for {
		select {
		case <-stop:
			return
		case <-t.C:
		}
		e.refreshAdapters()
		n++
		if n%15 != 0 {
			continue
		}
		now := time.Now()
		e.nat.Range(func(k, v any) bool {
			en := v.(*natEntry)
			if !en.done.IsZero() && now.Sub(en.done) > 2*time.Minute || en.done.IsZero() && now.Sub(en.created) > 24*time.Hour {
				e.nat.Delete(k)
			}
			return true
		})
		e.procs.Range(func(k, v any) bool {
			if now.Sub(v.(*procInfo).at) > time.Minute {
				e.procs.Delete(k)
			}
			return true
		})
	}
}

// socketLoop learns which process owns which local port as programs connect.
func (e *Engine) socketLoop(h windows.Handle) {
	var addr wdAddress
	for {
		if _, err := wdRecv(h, nil, &addr); err != nil {
			if e.isStopped() {
				return
			}
			continue
		}
		ev := addr.event()
		if ev != eventSocketConnect && ev != eventSocketBind {
			continue
		}
		port := addr.socketLocalPort()
		if port == 0 {
			continue
		}
		e.owner.Store(uint32(addr.socketProtocol())<<16|uint32(port), addr.socketPID())
	}
}

func (e *Engine) isStopped() bool {
	e.mu.Lock()
	defer e.mu.Unlock()
	return !e.running
}

// pidOf finds the process that owns a local port.
func (e *Engine) pidOf(proto uint8, port uint16, v6 bool) uint32 {
	if v, ok := e.owner.Load(uint32(proto)<<16 | uint32(port)); ok {
		return v.(uint32)
	}
	pid := tablePID(proto, port, v6)
	if pid != 0 {
		e.owner.Store(uint32(proto)<<16|uint32(port), pid)
	}
	return pid
}

func (e *Engine) proc(pid uint32) *procInfo {
	if v, ok := e.procs.Load(pid); ok {
		return v.(*procInfo)
	}
	p := &procInfo{at: time.Now()}
	if exe := apps.ProcessPath(pid); exe != "" {
		p.exe = exe
		p.name = strings.TrimSuffix(apps.Base(exe), ".exe")
		if strings.Contains(exe, `\`) {
			p.name = strings.TrimSuffix(exe[strings.LastIndex(exe, `\`)+1:], ".exe")
		}
		p.rule, p.has = matchApp(exe, e.config().Apps)
		if p.has {
			p.name = p.rule.Name
		}
	}
	e.procs.Store(pid, p)
	return p
}

type verdict int

const (
	pass verdict = iota
	redirect
	drop
)

// decide what to do with a new connection from pid to dst:port.
func (e *Engine) decide(pid uint32, dst net.IP, port uint16, cfg *Config) (verdict, *procInfo) {
	if pid == 0 || pid == 4 || pid == e.self || private(dst) {
		return pass, nil
	}
	p := e.proc(pid)
	if len(cfg.Sites) > 0 && (port == 443 || port == 80) {
		return redirect, p
	}
	if p.has {
		if p.rule.Adapter != "" {
			a, ok := e.adapter(p.rule.Adapter)
			switch {
			case ok && !a.IsDefault:
				return redirect, p
			case !ok && cfg.BlockIfGone:
				return drop, p
			}
		}
		if p.rule.limited() {
			return redirect, p // the proxy applies the limit
		}
	}
	return pass, p
}

func (e *Engine) packetLoop(h windows.Handle) {
	buf := make([]byte, mtuMax)
	var addr wdAddress
	for {
		n, err := wdRecv(h, buf, &addr)
		if err != nil {
			if e.isStopped() {
				return
			}
			continue
		}
		pkt := buf[:n]
		switch e.handle(pkt, &addr) {
		case drop:
			continue
		case redirect:
			wdChecksums(pkt, &addr)
		}
		wdSend(h, pkt, &addr)
	}
}

// handle returns pass (send unchanged), redirect (changed, send) or drop.
func (e *Engine) handle(pkt []byte, addr *wdAddress) verdict {
	if len(pkt) < 20 {
		return pass
	}
	cfg := e.config()
	if pkt[0]>>4 == 6 {
		return e.handleV6(pkt, &cfg)
	}
	ihl := int(pkt[0]&0x0f) * 4
	if ihl < 20 || len(pkt) < ihl+8 {
		return pass
	}
	proto := pkt[9]
	src := net.IP(pkt[12:16])
	dst := net.IP(pkt[16:20])
	l4 := pkt[ihl:]
	sp := binary.BigEndian.Uint16(l4[0:2])
	dp := binary.BigEndian.Uint16(l4[2:4])

	if proto == 17 { // UDP to port 443 = QUIC
		if private(dst) {
			return pass
		}
		if len(cfg.Sites) > 0 {
			return drop
		}
		if v, _ := e.decide(e.pidOf(17, sp, false), dst, dp, &cfg); v != pass {
			return drop
		}
		return pass
	}
	if proto != 6 || len(l4) < 20 {
		return pass
	}
	flags := l4[13]
	syn := flags&0x02 != 0 && flags&0x10 == 0

	// Proxy answering the program: make it look like it comes from the server.
	if sp == e.proxyPt {
		v, ok := e.nat.Load(dp)
		if !ok {
			return pass
		}
		en := v.(*natEntry)
		binary.BigEndian.PutUint16(l4[0:2], en.dstPort)
		reflect(pkt)
		addr.setInbound()
		return redirect
	}

	if v, ok := e.nat.Load(sp); ok && !syn {
		en := v.(*natEntry)
		if [4]byte(dst.To4()) == en.remoteIP {
			binary.BigEndian.PutUint16(l4[2:4], e.proxyPt)
			reflect(pkt)
			addr.setInbound()
			return redirect
		}
		return pass
	}
	if !syn {
		return pass
	}
	e.nat.Delete(sp) // port reused by a new connection
	pid := e.pidOf(6, sp, false)
	verdictNew, p := e.decide(pid, dst, dp, &cfg)
	switch verdictNew {
	case drop:
		e.blocked(&Conn{App: p.name, PID: pid, Host: dst.String(), Port: dp, Adapter: p.rule.Adapter, Via: "Blocked: adapter not connected", Blocked: true})
		return drop
	case pass:
		return pass
	}
	en := &natEntry{pid: pid, app: p.name, appRule: p.rule, hasRule: p.has, dstPort: dp, created: time.Now()}
	copy(en.localIP[:], src.To4())
	copy(en.remoteIP[:], dst.To4())
	e.nat.Store(sp, en)
	binary.BigEndian.PutUint16(l4[2:4], e.proxyPt)
	reflect(pkt)
	addr.setInbound()
	return redirect
}

func (e *Engine) handleV6(pkt []byte, cfg *Config) verdict {
	if len(pkt) < 48 {
		return pass
	}
	next := pkt[6]
	if next != 6 && next != 17 {
		return pass
	}
	l4 := pkt[40:]
	sp := binary.BigEndian.Uint16(l4[0:2])
	dp := binary.BigEndian.Uint16(l4[2:4])
	dst := net.IP(pkt[24:40])
	if dst.IsPrivate() || dst.IsLinkLocalUnicast() || dst.IsLoopback() {
		return pass
	}
	if next == 17 && len(cfg.Sites) > 0 {
		return drop
	}
	if next == 6 && len(cfg.Sites) > 0 && (dp == 443 || dp == 80) {
		return drop // fall back to IPv4 so website rules can apply
	}
	pid := e.pidOf(next, sp, true)
	if pid == 0 || pid == e.self {
		return pass
	}
	if p := e.proc(pid); p.has {
		if p.rule.limited() {
			return drop // use IPv4 so the limit applies
		}
		if p.rule.Adapter != "" {
			if a, ok := e.adapter(p.rule.Adapter); ok && !a.IsDefault || !ok && cfg.BlockIfGone {
				return drop
			}
		}
	}
	return pass
}

// reflect swaps the IPv4 source and destination addresses.
func reflect(pkt []byte) {
	var tmp [4]byte
	copy(tmp[:], pkt[12:16])
	copy(pkt[12:16], pkt[16:20])
	copy(pkt[16:20], tmp[:])
}

// tablePID asks Windows which process owns a local TCP/UDP port.
func tablePID(proto uint8, port uint16, v6 bool) uint32 {
	af := uint32(windows.AF_INET)
	if v6 {
		af = windows.AF_INET6
	}
	var proc *windows.LazyProc
	var class uint32
	if proto == 6 {
		proc, class = procGetExtendedTcpTable, 5 // TCP_TABLE_OWNER_PID_ALL
	} else {
		proc, class = procGetExtendedUdpTable, 1 // UDP_TABLE_OWNER_PID
	}
	size := uint32(64 * 1024)
	var buf []byte
	for i := 0; i < 3; i++ {
		buf = make([]byte, size)
		r, _, _ := proc.Call(uintptr(unsafe.Pointer(&buf[0])), uintptr(unsafe.Pointer(&size)), 0, uintptr(af), uintptr(class), 0)
		if r == 0 {
			break
		}
		if r != uintptr(windows.ERROR_INSUFFICIENT_BUFFER) {
			return 0
		}
	}
	n := int(binary.LittleEndian.Uint32(buf))
	var rowSize, portOff, pidOff int
	switch {
	case proto == 6 && !v6: // MIB_TCPROW_OWNER_PID
		rowSize, portOff, pidOff = 24, 8, 20
	case proto == 6 && v6: // MIB_TCP6ROW_OWNER_PID
		rowSize, portOff, pidOff = 56, 20, 52
	case !v6: // MIB_UDPROW_OWNER_PID
		rowSize, portOff, pidOff = 12, 4, 8
	default: // MIB_UDP6ROW_OWNER_PID
		rowSize, portOff, pidOff = 28, 20, 24
	}
	for i := 0; i < n; i++ {
		off := 4 + i*rowSize
		if off+rowSize > len(buf) {
			break
		}
		row := buf[off : off+rowSize]
		p := binary.BigEndian.Uint16(row[portOff : portOff+2]) // network byte order
		if p == port {
			return binary.LittleEndian.Uint32(row[pidOff : pidOff+4])
		}
	}
	return 0
}

var (
	iphlp                   = windows.NewLazySystemDLL("iphlpapi.dll")
	procGetExtendedTcpTable = iphlp.NewProc("GetExtendedTcpTable")
	procGetExtendedUdpTable = iphlp.NewProc("GetExtendedUdpTable")
)
