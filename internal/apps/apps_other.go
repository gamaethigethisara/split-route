//go:build !windows

package apps

import "errors"

var errWindowsOnly = errors.New("Split Route runs on Windows only")

func List() ([]App, error)            { return nil, errWindowsOnly }
func Icon(exe string) (string, error) { return "", errWindowsOnly }
