//go:build windows

package apps

import (
	"bytes"
	"encoding/base64"
	"errors"
	"image"
	"image/png"
	"sync"
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	shell32               = windows.NewLazySystemDLL("shell32.dll")
	procSHDefExtractIconW = shell32.NewProc("SHDefExtractIconW")
	user32                = windows.NewLazySystemDLL("user32.dll")
	procGetIconInfo       = user32.NewProc("GetIconInfo")
	procDestroyIcon       = user32.NewProc("DestroyIcon")
	procGetDC             = user32.NewProc("GetDC")
	procReleaseDC         = user32.NewProc("ReleaseDC")
	gdi32                 = windows.NewLazySystemDLL("gdi32.dll")
	procGetObjectW        = gdi32.NewProc("GetObjectW")
	procGetDIBits         = gdi32.NewProc("GetDIBits")
	procDeleteObject      = gdi32.NewProc("DeleteObject")
	iconCache             sync.Map // exe key -> data URL
)

const iconSize = 48

type iconInfo struct {
	FIcon    int32
	XHotspot uint32
	YHotspot uint32
	HbmMask  windows.Handle
	HbmColor windows.Handle
}

type bitmap struct {
	Type       int32
	Width      int32
	Height     int32
	WidthBytes int32
	Planes     uint16
	BitsPixel  uint16
	Bits       uintptr
}

type bitmapInfoHeader struct {
	Size          uint32
	Width         int32
	Height        int32
	Planes        uint16
	BitCount      uint16
	Compression   uint32
	SizeImage     uint32
	XPelsPerMeter int32
	YPelsPerMeter int32
	ClrUsed       uint32
	ClrImportant  uint32
}

// Icon returns the exe's icon as a PNG data URL.
func Icon(exe string) (string, error) {
	k := Key(exe)
	if v, ok := iconCache.Load(k); ok {
		return v.(string), nil
	}
	p, err := windows.UTF16PtrFromString(exe)
	if err != nil {
		return "", err
	}
	var large windows.Handle
	r, _, _ := procSHDefExtractIconW.Call(uintptr(unsafe.Pointer(p)), 0, 0,
		uintptr(unsafe.Pointer(&large)), 0, uintptr(iconSize))
	if r != 0 || large == 0 { // S_OK == 0
		return "", errors.New("no icon")
	}
	defer procDestroyIcon.Call(uintptr(large))

	img, err := iconImage(large)
	if err != nil {
		return "", err
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		return "", err
	}
	url := "data:image/png;base64," + base64.StdEncoding.EncodeToString(buf.Bytes())
	iconCache.Store(k, url)
	return url, nil
}

func iconImage(h windows.Handle) (*image.NRGBA, error) {
	var ii iconInfo
	if r, _, _ := procGetIconInfo.Call(uintptr(h), uintptr(unsafe.Pointer(&ii))); r == 0 {
		return nil, errors.New("GetIconInfo failed")
	}
	defer procDeleteObject.Call(uintptr(ii.HbmMask))
	if ii.HbmColor == 0 {
		return nil, errors.New("monochrome icon")
	}
	defer procDeleteObject.Call(uintptr(ii.HbmColor))

	var bm bitmap
	if r, _, _ := procGetObjectW.Call(uintptr(ii.HbmColor), unsafe.Sizeof(bm), uintptr(unsafe.Pointer(&bm))); r == 0 {
		return nil, errors.New("GetObject failed")
	}
	w, hgt := int(bm.Width), int(bm.Height)
	if w <= 0 || hgt <= 0 || w > 512 || hgt > 512 {
		return nil, errors.New("bad icon size")
	}

	hdc, _, _ := procGetDC.Call(0)
	defer procReleaseDC.Call(0, hdc)

	read := func(hbm windows.Handle) ([]byte, bool) {
		bi := bitmapInfoHeader{Size: 40, Width: int32(w), Height: -int32(hgt), Planes: 1, BitCount: 32}
		px := make([]byte, w*hgt*4)
		r, _, _ := procGetDIBits.Call(hdc, uintptr(hbm), 0, uintptr(hgt),
			uintptr(unsafe.Pointer(&px[0])), uintptr(unsafe.Pointer(&bi)), 0)
		return px, r != 0
	}
	color, ok := read(ii.HbmColor)
	if !ok {
		return nil, errors.New("GetDIBits failed")
	}

	hasAlpha := false
	for i := 3; i < len(color); i += 4 {
		if color[i] != 0 {
			hasAlpha = true
			break
		}
	}
	var mask []byte
	if !hasAlpha {
		mask, _ = read(ii.HbmMask)
	}

	img := image.NewNRGBA(image.Rect(0, 0, w, hgt))
	for i := 0; i < w*hgt; i++ {
		b, g, r, a := color[i*4], color[i*4+1], color[i*4+2], color[i*4+3]
		if !hasAlpha {
			a = 255
			if mask != nil && mask[i*4] != 0 { // white in the mask = transparent
				a = 0
			}
		}
		img.Pix[i*4], img.Pix[i*4+1], img.Pix[i*4+2], img.Pix[i*4+3] = r, g, b, a
	}
	return img, nil
}
