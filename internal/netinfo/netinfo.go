// Package netinfo lists the PC's network adapters: kind (built-in or USB),
// Wi-Fi network name, IPv4 address, gateway, status and live speed.
package netinfo

import (
	"sync"
	"time"
)

// Adapter is one network adapter as the UI shows it.
type Adapter struct {
	ID          string   `json:"id"`          // adapter GUID
	Index       uint32   `json:"index"`       // IPv4 interface index
	Name        string   `json:"name"`        // Windows connection name, e.g. "Wi-Fi 2"
	Description string   `json:"description"` // driver description
	Kind        string   `json:"kind"`        // "builtin" | "usb" | "other"
	Medium      string   `json:"medium"`      // "wifi" | "ethernet" | "other"
	Status      string   `json:"status"`      // "connected" | "disconnected"
	SSID        string   `json:"ssid"`
	Signal      int      `json:"signal"` // Wi-Fi signal quality 0-100, -1 if unknown
	IPv4        string   `json:"ipv4"`
	Prefix      int      `json:"prefix"`
	Gateway     string   `json:"gateway"`
	DNS         []string `json:"dns"`
	MAC         string   `json:"mac"`
	Metric      uint32   `json:"metric"`
	LinkMbps    uint64   `json:"linkMbps"`
	IsDefault   bool     `json:"isDefault"`  // carries the PC's normal internet traffic
	NetworkKey  string   `json:"networkKey"` // identifies the connected network (gateway + SSID)
	Nickname    string   `json:"nickname"`   // the user's name for that network
	RxBps       uint64   `json:"rxBps"`      // download, bytes per second
	TxBps       uint64   `json:"txBps"`      // upload, bytes per second
}

type counters struct {
	rx, tx uint64
	at     time.Time
}

// Sampler keeps the previous byte counters so it can report speed.
type Sampler struct {
	mu   sync.Mutex
	last map[uint64]counters // by interface LUID
}

func NewSampler() *Sampler {
	return &Sampler{last: map[uint64]counters{}}
}

func rate(now, prev uint64, secs float64) uint64 {
	if now < prev || secs <= 0 {
		return 0
	}
	return uint64(float64(now-prev) / secs)
}
