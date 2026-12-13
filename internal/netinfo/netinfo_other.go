//go:build !windows

package netinfo

import "errors"

// Snapshot is only implemented on Windows.
func (s *Sampler) Snapshot() ([]Adapter, error) {
	return nil, errors.New("Split Route runs on Windows only")
}
