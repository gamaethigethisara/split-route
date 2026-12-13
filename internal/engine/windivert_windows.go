//go:build windows

package engine

import (
	"bytes"
	_ "embed"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"unsafe"

	"golang.org/x/sys/windows"
)

// WinDivert 2.2.2 (LGPL-3.0), x64 files fetched by the build workflow.
//
//go:embed windivert/WinDivert.dll
var winDivertDLL []byte

//go:embed windivert/WinDivert64.sys
var winDivertSys []byte

const (
	layerNetwork = 0
	layerSocket  = 3

	flagSniff    = 0x0001
	flagRecvOnly = 0x0004

	eventSocketBind    = 3
	eventSocketConnect = 4

	shutdownBoth = 3
	mtuMax       = 40 + 0xFFFF
)

// wdAddress mirrors WINDIVERT_ADDRESS (80 bytes).
type wdAddress struct {
	Timestamp int64
	Bits      uint32 // Layer:8 Event:8 Sniffed:1 Outbound:1 Loopback:1 Impostor:1 IPv6:1 ...
	Reserved2 uint32
	Union     [64]byte
}

func (a *wdAddress) event() uint8      { return uint8(a.Bits >> 8) }
func (a *wdAddress) outbound() bool    { return a.Bits&(1<<17) != 0 }
func (a *wdAddress) setInbound()       { a.Bits &^= 1 << 17 }
func (a *wdAddress) socketPID() uint32 { return *(*uint32)(unsafe.Pointer(&a.Union[16])) }
func (a *wdAddress) socketLocalPort() uint16 {
	return *(*uint16)(unsafe.Pointer(&a.Union[52]))
}
func (a *wdAddress) socketProtocol() uint8 { return a.Union[56] }

type winDivert struct {
	open, recv, send, checksums, shutdown, close *windows.LazyProc
}

var wd *winDivert

// loadWinDivert writes the DLL and driver next to each other in
// %LOCALAPPDATA%\SplitRoute\windivert and loads the DLL.
func loadWinDivert() error {
	if wd != nil {
		return nil
	}
	if len(winDivertDLL) < 1024 || len(winDivertSys) < 1024 {
		return errors.New("this build does not include WinDivert")
	}
	base, err := os.UserCacheDir() // %LOCALAPPDATA%
	if err != nil {
		return err
	}
	dir := filepath.Join(base, "SplitRoute", "windivert")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	dllPath := filepath.Join(dir, "WinDivert.dll")
	for path, data := range map[string][]byte{dllPath: winDivertDLL, filepath.Join(dir, "WinDivert64.sys"): winDivertSys} {
		if old, err := os.ReadFile(path); err == nil && bytes.Equal(old, data) {
			continue
		}
		if err := os.WriteFile(path, data, 0o644); err != nil {
			return fmt.Errorf("could not write %s: %w", filepath.Base(path), err)
		}
	}
	dll := windows.NewLazyDLL(dllPath)
	if err := dll.Load(); err != nil {
		return fmt.Errorf("could not load WinDivert.dll: %w", err)
	}
	wd = &winDivert{
		open:      dll.NewProc("WinDivertOpen"),
		recv:      dll.NewProc("WinDivertRecv"),
		send:      dll.NewProc("WinDivertSend"),
		checksums: dll.NewProc("WinDivertHelperCalcChecksums"),
		shutdown:  dll.NewProc("WinDivertShutdown"),
		close:     dll.NewProc("WinDivertClose"),
	}
	return nil
}

func wdOpen(filter string, layer, priority int, flags uint64) (windows.Handle, error) {
	f, err := windows.BytePtrFromString(filter)
	if err != nil {
		return 0, err
	}
	pr := int16(priority)
	h, _, e := wd.open.Call(uintptr(unsafe.Pointer(f)), uintptr(layer), uintptr(uint16(pr)), uintptr(flags))
	if windows.Handle(h) == windows.InvalidHandle {
		switch e {
		case windows.ERROR_ACCESS_DENIED:
			return 0, errors.New("Split Route needs to run as administrator")
		case windows.ERROR_FILE_NOT_FOUND:
			return 0, errors.New("the WinDivert driver file is missing")
		case windows.Errno(577): // ERROR_INVALID_IMAGE_HASH
			return 0, errors.New("Windows blocked the WinDivert driver (driver signature)")
		case windows.Errno(1275): // ERROR_DRIVER_BLOCKED
			return 0, errors.New("Windows or antivirus blocked the WinDivert driver")
		}
		return 0, fmt.Errorf("WinDivert could not start: %v", e)
	}
	return windows.Handle(h), nil
}

func wdRecv(h windows.Handle, buf []byte, addr *wdAddress) (int, error) {
	var n uint32
	var p uintptr
	if len(buf) > 0 {
		p = uintptr(unsafe.Pointer(&buf[0]))
	}
	r, _, e := wd.recv.Call(uintptr(h), p, uintptr(len(buf)), uintptr(unsafe.Pointer(&n)), uintptr(unsafe.Pointer(addr)))
	if r == 0 {
		return 0, e
	}
	return int(n), nil
}

func wdSend(h windows.Handle, pkt []byte, addr *wdAddress) error {
	var n uint32
	r, _, e := wd.send.Call(uintptr(h), uintptr(unsafe.Pointer(&pkt[0])), uintptr(len(pkt)), uintptr(unsafe.Pointer(&n)), uintptr(unsafe.Pointer(addr)))
	if r == 0 {
		return e
	}
	return nil
}

func wdChecksums(pkt []byte, addr *wdAddress) {
	wd.checksums.Call(uintptr(unsafe.Pointer(&pkt[0])), uintptr(len(pkt)), uintptr(unsafe.Pointer(addr)), 0)
}

func wdClose(h windows.Handle) {
	wd.shutdown.Call(uintptr(h), shutdownBoth)
	wd.close.Call(uintptr(h))
}
