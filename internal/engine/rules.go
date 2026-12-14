// Package engine sends chosen programs' and websites' connections out of
// the network adapter the user picked.
//
// How it works on Windows: WinDivert watches new outbound TCP connections.
// When one belongs to a routed program, or goes to port 80/443 while website
// rules exist, its packets are reflected into a local proxy (the WinDivert
// "streamdump" technique). The proxy reads the site name from the TLS
// ClientHello (SNI) or the HTTP Host header, picks the adapter (website rule,
// then app rule, then the normal connection) and opens the real connection
// from that adapter's IPv4 address. Windows' strong-host model then sends it
// out of that adapter. QUIC (UDP 443) and new IPv6 connections of routed
// traffic are dropped so programs fall back to IPv4 TCP.
package engine

import (
	"net"
	"os"
	"strings"
	"time"

	"github.com/gamaethigethisara/split-route/internal/apps"
)

// AppRule sends a program (and its helpers in the same folder) via an adapter.
type AppRule struct {
	Key     string // apps.Key of the exe
	Name    string
	Adapter string // adapter GUID, "" = normal internet
	Down    int    // download limit, kbps (0 = none)
	Up      int    // upload limit, kbps (0 = none)
}

func (r AppRule) limited() bool { return r.Down > 0 || r.Up > 0 }

// SiteRule sends a set of domains (and their subdomains) via an adapter.
type SiteRule struct {
	ID      string
	Name    string
	Domains []string
	Adapter string // "" = normal internet (or the program's own rule)
	Down    int    // kbps, 0 = none
	Up      int
}

// Config is what the engine needs from the user's settings.
type Config struct {
	On          bool
	Apps        []AppRule
	Sites       []SiteRule
	BlockIfGone bool // chosen adapter not connected: block instead of normal connection
}

// Adapter is the part of an adapter the engine uses.
type Adapter struct {
	ID        string
	Name      string // e.g. "USB adapter · Hutch 2.4"
	IP        net.IP // IPv4, nil if none
	IsDefault bool
}

// Conn is one connection the engine is handling, for the Activity screen.
type Conn struct {
	ID      uint64    `json:"id"`
	App     string    `json:"app"`
	PID     uint32    `json:"pid"`
	Host    string    `json:"host"` // site name, or IP if unknown
	Port    uint16    `json:"port"`
	Adapter string    `json:"adapter"` // adapter GUID, "" = normal connection
	Via     string    `json:"via"`     // why: "App rule", "Website: YouTube", "Normal connection"
	Limit   string    `json:"limit"`   // e.g. "↓ 2 Mbps  ↑ 1 Mbps"
	Rx      uint64    `json:"rx"`
	Tx      uint64    `json:"tx"`
	Started time.Time `json:"started"`
	Blocked bool      `json:"blocked"`
}

// Status is shown in the UI.
type Status struct {
	Running bool   `json:"running"`
	Error   string `json:"error"`
	QUICOff bool   `json:"quicOff"` // QUIC blocked for everything while website rules exist
}

// broadDir says whether a folder holds many unrelated programs, in which case
// an app rule matches only its exact exe and not everything in the folder.
func broadDir(dir string) bool {
	if dir == "" || len(dir) <= 3 { // "c:" or "c:\"
		return true
	}
	win := strings.ToLower(os.Getenv("SystemRoot"))
	if win == "" {
		win = `c:\windows`
	}
	if dir == win || strings.HasPrefix(dir, win+`\`) {
		return true
	}
	for _, env := range []string{"ProgramFiles", "ProgramFiles(x86)", "ProgramW6432", "LOCALAPPDATA", "APPDATA", "USERPROFILE", "ProgramData"} {
		if v := strings.ToLower(strings.TrimRight(os.Getenv(env), `\`)); v != "" && dir == v {
			return true
		}
	}
	for _, suffix := range []string{`\appdata\local\programs`, `\program files\windowsapps`, `\downloads`, `\desktop`} {
		if strings.HasSuffix(dir, suffix) {
			return true
		}
	}
	return false
}

// matchApp finds the rule for a running program's exe path.
func matchApp(exe string, rules []AppRule) (AppRule, bool) {
	k := apps.Key(exe)
	for _, r := range rules {
		if r.Key == k {
			return r, true
		}
	}
	for _, r := range rules {
		d := apps.Dir(r.Key)
		if !broadDir(d) && strings.HasPrefix(k, d+`\`) {
			return r, true
		}
	}
	return AppRule{}, false
}

// matchSite finds the website rule for a host name.
func matchSite(host string, rules []SiteRule) (SiteRule, bool) {
	host = strings.TrimSuffix(strings.ToLower(host), ".")
	if host == "" {
		return SiteRule{}, false
	}
	for _, r := range rules {
		for _, d := range r.Domains {
			if host == d || strings.HasSuffix(host, "."+d) {
				return r, true
			}
		}
	}
	return SiteRule{}, false
}

// CleanDomain turns user input such as "https://www.YouTube.com/watch" into
// "youtube.com". It returns "" for input that is not a domain.
func CleanDomain(s string) string {
	s = strings.ToLower(strings.TrimSpace(s))
	if i := strings.Index(s, "://"); i >= 0 {
		s = s[i+3:]
	}
	if i := strings.IndexAny(s, "/?#"); i >= 0 {
		s = s[:i]
	}
	if i := strings.LastIndex(s, ":"); i >= 0 {
		s = s[:i]
	}
	s = strings.TrimPrefix(s, "*.")
	s = strings.TrimPrefix(s, "www.")
	s = strings.Trim(s, ".")
	if s == "" || !strings.Contains(s, ".") || net.ParseIP(s) != nil {
		return ""
	}
	for _, r := range s {
		if !(r >= 'a' && r <= 'z' || r >= '0' && r <= '9' || r == '-' || r == '.') {
			return ""
		}
	}
	return s
}

// private says whether an IPv4 address is on a local network, which is
// never rerouted (router pages, printers, other PCs).
func private(ip net.IP) bool {
	ip4 := ip.To4()
	if ip4 == nil {
		return true
	}
	return ip4.IsPrivate() || ip4.IsLoopback() || ip4.IsLinkLocalUnicast() ||
		ip4.IsMulticast() || ip4.Equal(net.IPv4bcast) || ip4[0] == 0
}

// Preset is a ready-made website rule.
type Preset struct {
	Name    string   `json:"name"`
	Domains []string `json:"domains"`
}

// Presets for sites that use several domains.
var Presets = []Preset{
	{"YouTube", []string{"youtube.com", "googlevideo.com", "ytimg.com", "ggpht.com", "youtubei.googleapis.com", "youtube-nocookie.com", "youtu.be"}},
	{"Facebook", []string{"facebook.com", "fbcdn.net", "facebook.net", "fbsbx.com", "messenger.com"}},
	{"Instagram", []string{"instagram.com", "cdninstagram.com"}},
	{"WhatsApp", []string{"whatsapp.com", "whatsapp.net"}},
	{"TikTok", []string{"tiktok.com", "tiktokcdn.com", "tiktokv.com", "byteoversea.com", "ibytedtos.com", "tiktokcdn-us.com"}},
	{"Netflix", []string{"netflix.com", "nflxvideo.net", "nflximg.net", "nflxext.com", "nflxso.net"}},
}

// limitWants lists the speed limits of all rules, by rule id.
func limitWants(cfg Config) map[string][2]int {
	w := map[string][2]int{}
	for _, r := range cfg.Apps {
		if r.limited() {
			w["app:"+r.Key] = [2]int{r.Down, r.Up}
		}
	}
	for _, r := range cfg.Sites {
		if r.Down > 0 || r.Up > 0 {
			w["site:"+r.ID] = [2]int{r.Down, r.Up}
		}
	}
	return w
}
