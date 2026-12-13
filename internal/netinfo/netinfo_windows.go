//go:build windows

package netinfo

import (
	"net"
	"os/exec"
	"sort"
	"strconv"
	"strings"
	"syscall"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

const (
	gaaFlagSkipAnycast     = 0x2
	gaaFlagSkipMulticast   = 0x4
	gaaFlagIncludeGateways = 0x80

	ifTypeEthernet = 6
	ifTypeLoopback = 24
	ifTypeWifi     = 71
	ifOperUp       = 1

	wlanStateConnected    = 1
	wlanOpcodeCurrentConn = 7

	// Network adapters device class; each adapter's Connection subkey holds
	// PnPInstanceId, which tells PCI (built-in) from USB.
	netClassKey = `SYSTEM\CurrentControlSet\Control\Network\{4D36E972-E325-11CE-BFC1-08002BE10318}\`
)

var (
	iphlpapi             = windows.NewLazySystemDLL("iphlpapi.dll")
	procGetIfEntry2      = iphlpapi.NewProc("GetIfEntry2")
	procGetBestInterface = iphlpapi.NewProc("GetBestInterface")

	wlanapi                = windows.NewLazySystemDLL("wlanapi.dll")
	procWlanOpenHandle     = wlanapi.NewProc("WlanOpenHandle")
	procWlanCloseHandle    = wlanapi.NewProc("WlanCloseHandle")
	procWlanEnumInterfaces = wlanapi.NewProc("WlanEnumInterfaces")
	procWlanQueryInterface = wlanapi.NewProc("WlanQueryInterface")
	procWlanFreeMemory     = wlanapi.NewProc("WlanFreeMemory")
)

// mibIfRow2 mirrors MIB_IF_ROW2 (netioapi.h). Go's natural alignment gives
// the same layout as the C struct on amd64 and arm64.
type mibIfRow2 struct {
	Luid              uint64
	Index             uint32
	Guid              windows.GUID
	Alias             [257]uint16
	Description       [257]uint16
	PhysLen           uint32
	Phys              [32]byte
	PermPhys          [32]byte
	Mtu               uint32
	Type              uint32
	TunnelType        uint32
	MediaType         uint32
	PhysMedium        uint32
	AccessType        uint32
	DirectionType     uint32
	Flags             uint8
	OperStatus        uint32
	AdminStatus       uint32
	MediaConnectState uint32
	NetworkGuid       windows.GUID
	ConnectionType    uint32
	TransmitLinkSpeed uint64
	ReceiveLinkSpeed  uint64
	InOctets          uint64
	InUcastPkts       uint64
	InNUcastPkts      uint64
	InDiscards        uint64
	InErrors          uint64
	InUnknownProtos   uint64
	InUcastOctets     uint64
	InMulticastOctets uint64
	InBroadcastOctets uint64
	OutOctets         uint64
	OutUcastPkts      uint64
	OutNUcastPkts     uint64
	OutDiscards       uint64
	OutErrors         uint64
	OutUcastOctets    uint64
	OutMulticastOcts  uint64
	OutBroadcastOcts  uint64
	OutQLen           uint64
}

// WLAN_INTERFACE_INFO
type wlanIfInfo struct {
	Guid  windows.GUID
	Desc  [256]uint16
	State uint32
}

// WLAN_INTERFACE_INFO_LIST header; the items follow it.
type wlanIfList struct {
	Count uint32
	Index uint32
	First wlanIfInfo
}

// WLAN_CONNECTION_ATTRIBUTES up to the rates we use.
type wlanConnAttr struct {
	State         uint32
	Mode          uint32
	Profile       [256]uint16
	SSIDLen       uint32
	SSID          [32]byte
	BSSID         [6]byte
	BssType       uint32
	PhyType       uint32
	PhyIndex      uint32
	SignalQuality uint32
	RxRate        uint32
	TxRate        uint32
}

type wifiConn struct {
	ssid   string
	signal int
}

// Snapshot lists the physical adapters, default one first.
func (s *Sampler) Snapshot() ([]Adapter, error) {
	head, err := adapterAddresses()
	if err != nil {
		return nil, err
	}
	wifi := wifiConnections()
	defIdx := defaultIfIndex()
	now := time.Now()

	s.mu.Lock()
	defer s.mu.Unlock()

	var out []Adapter
	for aa := head; aa != nil; aa = aa.Next {
		if aa.IfType == ifTypeLoopback {
			continue
		}
		guid := windows.BytePtrToString(aa.AdapterName)
		kind := adapterKind(guid)
		if kind == "" {
			continue // virtual adapter (VPN, Hyper-V, tunnels...)
		}
		a := Adapter{
			ID:          guid,
			Index:       aa.IfIndex,
			Name:        windows.UTF16PtrToString(aa.FriendlyName),
			Description: windows.UTF16PtrToString(aa.Description),
			Kind:        kind,
			Medium:      medium(aa.IfType),
			Status:      "disconnected",
			Signal:      -1,
			Metric:      aa.Ipv4Metric,
			DNS:         []string{},
		}
		if aa.OperStatus == ifOperUp {
			a.Status = "connected"
		}
		if aa.PhysicalAddressLength > 0 && aa.PhysicalAddressLength <= uint32(len(aa.PhysicalAddress)) {
			a.MAC = strings.ToUpper(net.HardwareAddr(aa.PhysicalAddress[:aa.PhysicalAddressLength]).String())
		}
		for u := aa.FirstUnicastAddress; u != nil; u = u.Next {
			if ip4 := u.Address.IP().To4(); ip4 != nil && !(ip4[0] == 169 && ip4[1] == 254) {
				a.IPv4 = ip4.String()
				a.Prefix = int(u.OnLinkPrefixLength)
				break
			}
		}
		for g := aa.FirstGatewayAddress; g != nil; g = g.Next {
			if ip4 := g.Address.IP().To4(); ip4 != nil {
				a.Gateway = ip4.String()
				break
			}
		}
		for d := aa.FirstDnsServerAddress; d != nil; d = d.Next {
			if ip4 := d.Address.IP().To4(); ip4 != nil {
				a.DNS = append(a.DNS, ip4.String())
			}
		}
		if sp := aa.ReceiveLinkSpeed; sp > 0 && sp != ^uint64(0) {
			a.LinkMbps = sp / 1_000_000
		}
		if w, ok := wifi[strings.ToUpper(guid)]; ok {
			a.SSID = w.ssid
			a.Signal = w.signal
		}
		a.IsDefault = a.Status == "connected" && aa.IfIndex == defIdx
		if a.Status == "connected" && a.Gateway != "" {
			a.NetworkKey = "gw=" + a.Gateway + ";ssid=" + a.SSID
		}

		row := mibIfRow2{Luid: aa.Luid}
		if r, _, _ := procGetIfEntry2.Call(uintptr(unsafe.Pointer(&row))); r == 0 {
			if prev, ok := s.last[aa.Luid]; ok {
				secs := now.Sub(prev.at).Seconds()
				a.RxBps = rate(row.InOctets, prev.rx, secs)
				a.TxBps = rate(row.OutOctets, prev.tx, secs)
			}
			s.last[aa.Luid] = counters{rx: row.InOctets, tx: row.OutOctets, at: now}
		}
		out = append(out, a)
	}

	order := map[string]int{"builtin": 0, "usb": 1, "other": 2}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].IsDefault != out[j].IsDefault {
			return out[i].IsDefault
		}
		if order[out[i].Kind] != order[out[j].Kind] {
			return order[out[i].Kind] < order[out[j].Kind]
		}
		return out[i].Name < out[j].Name
	})
	return out, nil
}

func adapterAddresses() (*windows.IpAdapterAddresses, error) {
	size := uint32(16 * 1024)
	for i := 0; i < 4; i++ {
		buf := make([]byte, size)
		aa := (*windows.IpAdapterAddresses)(unsafe.Pointer(&buf[0]))
		err := windows.GetAdaptersAddresses(windows.AF_UNSPEC,
			gaaFlagIncludeGateways|gaaFlagSkipAnycast|gaaFlagSkipMulticast, 0, aa, &size)
		if err == nil {
			return aa, nil
		}
		if err != windows.ERROR_BUFFER_OVERFLOW {
			return nil, err
		}
	}
	return nil, windows.ERROR_BUFFER_OVERFLOW
}

// adapterKind says "builtin", "usb" or "other" for a hardware adapter and ""
// for a software (virtual) one.
func adapterKind(guid string) string {
	k, err := registry.OpenKey(registry.LOCAL_MACHINE, netClassKey+guid+`\Connection`, registry.QUERY_VALUE)
	if err != nil {
		return ""
	}
	defer k.Close()
	id, _, err := k.GetStringValue("PnPInstanceId")
	if err != nil {
		return ""
	}
	id = strings.ToUpper(id)
	switch {
	case strings.HasPrefix(id, `USB\`):
		return "usb"
	case strings.HasPrefix(id, `PCI\`), strings.HasPrefix(id, `ACPI\`), strings.HasPrefix(id, `SD\`):
		return "builtin"
	case strings.HasPrefix(id, `ROOT\`), strings.HasPrefix(id, `SWD\`), strings.HasPrefix(id, `{`),
		strings.HasPrefix(id, `BTH`): // Bluetooth PAN: not useful for routing

		return ""
	default:
		return "other"
	}
}

func medium(ifType uint32) string {
	switch ifType {
	case ifTypeWifi:
		return "wifi"
	case ifTypeEthernet:
		return "ethernet"
	}
	return "other"
}

// defaultIfIndex is the interface Windows would use to reach the internet.
func defaultIfIndex() uint32 {
	var idx uint32
	dest := uint32(0x08080808) // 8.8.8.8, same in either byte order
	if r, _, _ := procGetBestInterface.Call(uintptr(dest), uintptr(unsafe.Pointer(&idx))); r != 0 {
		return 0
	}
	return idx
}

// wifiConnections maps adapter GUID (upper case, with braces) to the Wi-Fi
// network it is connected to.
func wifiConnections() map[string]wifiConn {
	res := map[string]wifiConn{}
	if procWlanOpenHandle.Find() != nil {
		return res // no WLAN service on this PC
	}
	var negotiated uint32
	var h windows.Handle
	if r, _, _ := procWlanOpenHandle.Call(2, 0, uintptr(unsafe.Pointer(&negotiated)), uintptr(unsafe.Pointer(&h))); r != 0 {
		return res
	}
	defer procWlanCloseHandle.Call(uintptr(h), 0)

	var list *wlanIfList
	if r, _, _ := procWlanEnumInterfaces.Call(uintptr(h), 0, uintptr(unsafe.Pointer(&list))); r != 0 || list == nil {
		return res
	}
	defer procWlanFreeMemory.Call(uintptr(unsafe.Pointer(list)))

	items := unsafe.Slice(&list.First, list.Count)
	for i := range items {
		it := &items[i]
		if it.State != wlanStateConnected {
			continue
		}
		var size uint32
		var attr *wlanConnAttr
		r, _, _ := procWlanQueryInterface.Call(uintptr(h), uintptr(unsafe.Pointer(&it.Guid)),
			wlanOpcodeCurrentConn, 0, uintptr(unsafe.Pointer(&size)), uintptr(unsafe.Pointer(&attr)), 0)
		if r != 0 || attr == nil {
			continue
		}
		n := attr.SSIDLen
		if n > 32 {
			n = 32
		}
		res[strings.ToUpper(it.Guid.String())] = wifiConn{
			ssid:   string(attr.SSID[:n]),
			signal: int(attr.SignalQuality),
		}
		procWlanFreeMemory.Call(uintptr(unsafe.Pointer(attr)))
	}
	return res
}

// Addr is an adapter's ID and IPv4 address, for the routing engine.
type Addr struct {
	ID        string
	Index     uint32
	IP        net.IP
	IsDefault bool
}

// Addrs lists connected hardware adapters with an IPv4 address. It is cheap
// and does not touch the speed counters.
func Addrs() []Addr {
	head, err := adapterAddresses()
	if err != nil {
		return nil
	}
	defIdx := defaultIfIndex()
	var out []Addr
	for aa := head; aa != nil; aa = aa.Next {
		if aa.IfType == ifTypeLoopback || aa.OperStatus != ifOperUp {
			continue
		}
		guid := windows.BytePtrToString(aa.AdapterName)
		if adapterKind(guid) == "" {
			continue
		}
		for u := aa.FirstUnicastAddress; u != nil; u = u.Next {
			if ip4 := u.Address.IP().To4(); ip4 != nil && !(ip4[0] == 169 && ip4[1] == 254) {
				out = append(out, Addr{ID: guid, Index: aa.IfIndex, IP: ip4, IsDefault: aa.IfIndex == defIdx})
				break
			}
		}
	}
	return out
}

// SetPreferred makes the chosen adapter carry the PC's normal internet
// (interface metric 10, others 500). An empty id gives every adapter back
// its automatic metric.
func SetPreferred(id string) error {
	head, err := adapterAddresses()
	if err != nil {
		return err
	}
	var script strings.Builder
	for aa := head; aa != nil; aa = aa.Next {
		guid := windows.BytePtrToString(aa.AdapterName)
		if aa.IfType == ifTypeLoopback || adapterKind(guid) == "" {
			continue
		}
		idx := strconv.FormatUint(uint64(aa.IfIndex), 10)
		switch {
		case id == "":
			script.WriteString("Set-NetIPInterface -InterfaceIndex " + idx + " -AddressFamily IPv4 -AutomaticMetric Enabled -ErrorAction SilentlyContinue;")
		case strings.EqualFold(guid, id):
			script.WriteString("Set-NetIPInterface -InterfaceIndex " + idx + " -AddressFamily IPv4 -InterfaceMetric 10 -ErrorAction SilentlyContinue;")
		default:
			script.WriteString("Set-NetIPInterface -InterfaceIndex " + idx + " -AddressFamily IPv4 -InterfaceMetric 500 -ErrorAction SilentlyContinue;")
		}
	}
	if script.Len() == 0 {
		return nil
	}
	cmd := exec.Command("powershell.exe", "-NoProfile", "-NonInteractive", "-Command", script.String())
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: 0x08000000}
	return cmd.Run()
}
