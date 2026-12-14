//go:build windows

package engine

import (
	"bufio"
	"io"
	"net"
	"os"
	"os/exec"
	"sort"
	"sync/atomic"
	"syscall"
	"time"
)

func (e *Engine) acceptLoop(ln *net.TCPListener) {
	for {
		c, err := ln.AcceptTCP()
		if err != nil {
			if e.isStopped() {
				return
			}
			time.Sleep(50 * time.Millisecond)
			continue
		}
		go e.serve(c)
	}
}

// serve handles one redirected connection: find where the program wanted to
// go, choose the adapter and connect from it.
func (e *Engine) serve(c *net.TCPConn) {
	defer c.Close()
	ra := c.RemoteAddr().(*net.TCPAddr)
	v, ok := e.nat.Load(uint16(ra.Port))
	if !ok {
		return
	}
	en := v.(*natEntry)
	if !ra.IP.To4().Equal(net.IP(en.remoteIP[:])) {
		return
	}
	defer func() { en.done = time.Now() }()

	cfg := e.config()
	dst := net.IP(en.remoteIP[:])
	conn := &Conn{App: en.app, PID: en.pid, Host: dst.String(), Port: en.dstPort, Started: time.Now(), Via: "Normal connection"}

	br := bufio.NewReaderSize(c, 16384)
	adapterID := ""
	limitID, down, upK := "", 0, 0
	if len(cfg.Sites) > 0 && (en.dstPort == 443 || en.dstPort == 80) {
		c.SetReadDeadline(time.Now().Add(3 * time.Second))
		if host := sniffHost(br, en.dstPort); host != "" {
			conn.Host = host
			if r, ok := matchSite(host, cfg.Sites); ok {
				adapterID, conn.Via = r.Adapter, "Website: "+r.Name
				if r.Down > 0 || r.Up > 0 {
					limitID, down, upK = "site:"+r.ID, r.Down, r.Up
				}
			}
		}
		c.SetReadDeadline(time.Time{})
	}
	if en.hasRule {
		if adapterID == "" && en.appRule.Adapter != "" {
			adapterID = en.appRule.Adapter
			if conn.Via == "Normal connection" {
				conn.Via = "App rule"
			}
		}
		if limitID == "" && en.appRule.limited() {
			limitID, down, upK = "app:"+en.appRule.Key, en.appRule.Down, en.appRule.Up
			if conn.Via == "Normal connection" {
				conn.Via = "App speed limit"
			}
		}
	}
	conn.Limit = limitText(down, upK)
	downB, upB := e.limits.get(limitID)

	d := net.Dialer{Timeout: 15 * time.Second, KeepAlive: 30 * time.Second}
	if adapterID != "" {
		if a, ok := e.adapter(adapterID); ok {
			d.LocalAddr = &net.TCPAddr{IP: a.IP}
			conn.Adapter = adapterID
		} else if cfg.BlockIfGone {
			conn.Blocked, conn.Via, conn.Adapter = true, "Blocked: adapter not connected", adapterID
			e.blocked(conn)
			return
		} else {
			conn.Via += " (adapter not connected, normal connection used)"
		}
	}

	up, err := d.Dial("tcp4", net.JoinHostPort(dst.String(), itoa(en.dstPort)))
	if err != nil {
		return
	}
	defer up.Close()

	conn.ID = e.nextID.Add(1)
	e.conns.Store(conn.ID, conn)
	defer e.conns.Delete(conn.ID)

	done := make(chan struct{}, 2)
	go func() {
		io.Copy(&limitedWriter{w: up, n: &conn.Tx, b: upB}, br)
		if t, ok := up.(*net.TCPConn); ok {
			t.CloseWrite()
		}
		done <- struct{}{}
	}()
	go func() {
		io.Copy(&limitedWriter{w: c, n: &conn.Rx, b: downB}, up)
		c.CloseWrite()
		done <- struct{}{}
	}()
	<-done
	<-done
}

// blocked records a blocked connection for 15 s (once per app and host).
func (e *Engine) blocked(c *Conn) {
	key := "blocked:" + c.App + "|" + c.Host
	if _, dup := e.conns.LoadOrStore(key, c); dup {
		return
	}
	c.Started = time.Now()
	time.AfterFunc(15*time.Second, func() { e.conns.Delete(key) })
}

// Conns lists the connections the engine is handling now, newest first.
func (e *Engine) Conns() []Conn {
	var out []Conn
	e.conns.Range(func(_, v any) bool {
		c := v.(*Conn)
		cp := *c
		cp.Rx = atomic.LoadUint64(&c.Rx)
		cp.Tx = atomic.LoadUint64(&c.Tx)
		out = append(out, cp)
		return true
	})
	sort.Slice(out, func(i, j int) bool { return out[i].Started.After(out[j].Started) })
	return out
}

// allowFirewall lets the redirected connections reach the local proxy.
func allowFirewall() {
	exe, err := os.Executable()
	if err != nil {
		return
	}
	run("netsh", "advfirewall", "firewall", "delete", "rule", "name=Split Route proxy")
	run("netsh", "advfirewall", "firewall", "add", "rule", "name=Split Route proxy", "dir=in", "action=allow",
		"program="+exe, "enable=yes", "profile=any", "protocol=TCP")
}

func run(name string, args ...string) error {
	cmd := exec.Command(name, args...)
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: 0x08000000} // CREATE_NO_WINDOW
	return cmd.Run()
}
