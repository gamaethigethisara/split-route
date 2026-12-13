//go:build !windows

package netinfo

import (
	"errors"
	"net"
)

// Snapshot is only implemented on Windows.
func (s *Sampler) Snapshot() ([]Adapter, error) {
	return nil, errors.New("Split Route runs on Windows only")
}

// Addr is an adapter's ID and IPv4 address, for the routing engine.
type Addr struct {
	ID        string
	Index     uint32
	IP        net.IP
	IsDefault bool
}

func Addrs() []Addr                { return nil }
func SetPreferred(id string) error { return errors.New("Split Route runs on Windows only") }
