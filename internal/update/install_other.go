//go:build !windows

package update

import "errors"

func Install(newExe string) error { return errors.New("updates install on Windows only") }
func WaitForExit(pid int)         {}
func Cleanup()                    {}
