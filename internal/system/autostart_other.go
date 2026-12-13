//go:build !windows

package system

import "errors"

func Autostart() bool            { return false }
func SetAutostart(on bool) error { return errors.New("Windows only") }
