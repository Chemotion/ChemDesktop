package core

import (
	"bytes"
	"encoding/binary"
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"io/fs"
	"strings"
)

type TrayConfig struct {
	AssetsFS   fs.FS
	OpenApp    func()
	ModuleActs []TrayAction
	ExitApp    func()
}

// TrayIconBytes returns the embedded icon payload appropriate for the target OS.
func TrayIconBytes(assetsFS fs.FS, goos string) []byte {
	if assetsFS == nil {
		return nil
	}
	if goos == "windows" {
		if data, err := fs.ReadFile(assetsFS, "assets/icon.ico"); err == nil && len(data) > 0 {
			return data
		}
	}
	if data, err := fs.ReadFile(assetsFS, "assets/icon.png"); err == nil {
		return data
	}
	return nil
}

// trayAlertColor is the dot the tray icon carries while something needs the user.
var trayAlertColor = color.RGBA{R: 0xe5, G: 0x48, B: 0x4d, A: 0xff}

// TrayAlertIconBytes returns the tray icon with an alert dot in its lower right
// corner, encoded like TrayIconBytes (ICO on Windows, PNG elsewhere). It is drawn
// from assets/icon.png, so there is no second icon file to keep in step.
func TrayAlertIconBytes(assetsFS fs.FS, goos string) []byte {
	if assetsFS == nil {
		return nil
	}
	data, err := fs.ReadFile(assetsFS, "assets/icon.png")
	if err != nil {
		return nil
	}
	src, err := png.Decode(bytes.NewReader(data))
	if err != nil {
		return nil
	}
	img := withAlertDot(src)
	if goos == "windows" {
		return encodeICO(img)
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		return nil
	}
	return buf.Bytes()
}

// withAlertDot copies src and draws a filled dot with a white ring over its
// lower right corner.
func withAlertDot(src image.Image) *image.RGBA {
	b := src.Bounds()
	img := image.NewRGBA(image.Rect(0, 0, b.Dx(), b.Dy()))
	draw.Draw(img, img.Bounds(), src, b.Min, draw.Src)

	size := b.Dx()
	if b.Dy() < size {
		size = b.Dy()
	}
	outer := float64(size) * 0.25
	inner := outer * 0.78
	cx := float64(b.Dx()) - outer - 0.5
	cy := float64(b.Dy()) - outer - 0.5
	for y := 0; y < b.Dy(); y++ {
		for x := 0; x < b.Dx(); x++ {
			dx, dy := float64(x)-cx, float64(y)-cy
			d2 := dx*dx + dy*dy
			switch {
			case d2 <= inner*inner:
				img.SetRGBA(x, y, trayAlertColor)
			case d2 <= outer*outer:
				img.SetRGBA(x, y, color.RGBA{R: 0xff, G: 0xff, B: 0xff, A: 0xff})
			}
		}
	}
	return img
}

// encodeICO wraps img in a single-image .ico with a 32-bit BGRA bitmap (not a
// PNG payload), which every Windows version loads.
func encodeICO(img *image.RGBA) []byte {
	w, h := img.Bounds().Dx(), img.Bounds().Dy()
	if w > 256 || h > 256 {
		return nil
	}
	maskStride := ((w + 31) / 32) * 4
	pixelBytes := w * h * 4
	imageSize := 40 + pixelBytes + maskStride*h

	var buf bytes.Buffer
	le := func(v any) { _ = binary.Write(&buf, binary.LittleEndian, v) }
	dim := func(n int) uint8 { return uint8(n % 256) } // 256 is written as 0
	// ICONDIR
	le(uint16(0))
	le(uint16(1)) // icon
	le(uint16(1)) // one image
	// ICONDIRENTRY
	le(dim(w))
	le(dim(h))
	le(uint8(0)) // no palette
	le(uint8(0))
	le(uint16(1))  // planes
	le(uint16(32)) // bits per pixel
	le(uint32(imageSize))
	le(uint32(6 + 16))
	// BITMAPINFOHEADER; the height counts the XOR and AND bitmaps together
	le(uint32(40))
	le(int32(w))
	le(int32(2 * h))
	le(uint16(1))
	le(uint16(32))
	le(uint32(0)) // BI_RGB
	le(uint32(pixelBytes + maskStride*h))
	le(int32(0))
	le(int32(0))
	le(uint32(0))
	le(uint32(0))
	// XOR bitmap: BGRA rows, bottom-up, straight (not premultiplied) alpha
	for y := h - 1; y >= 0; y-- {
		for x := 0; x < w; x++ {
			c := color.NRGBAModel.Convert(img.At(x, y)).(color.NRGBA)
			buf.Write([]byte{c.B, c.G, c.R, c.A})
		}
	}
	// AND mask: all zero, the alpha channel already carries transparency
	buf.Write(make([]byte, maskStride*h))
	return buf.Bytes()
}

// ShouldDisableTray reports whether the system tray should be skipped for this run.
func ShouldDisableTray(noTrayFlag bool, goos string, getenv func(string) string) bool {
	if noTrayFlag {
		return true
	}
	if env := strings.TrimSpace(getenv("CHEMDESKTOP_NO_TRAY")); env == "1" || strings.EqualFold(env, "true") {
		return true
	}
	if goos == "linux" {
		if getenv("DBUS_SESSION_BUS_ADDRESS") == "" && getenv("DISPLAY") == "" && getenv("WAYLAND_DISPLAY") == "" {
			return true
		}
	}
	return false
}

// menuEntry is the part of a systray menu item that a TrayItem drives.
type menuEntry interface {
	SetTitle(string)
	Enable()
	Disable()
	Show()
	Hide()
}

// menuEntryApplier applies a TrayItem's state to its menu entry. A hidden entry
// is left alone until it is shown again (it then gets the latest title and
// state): on Windows changing the title of a hidden entry would put it back
// into the menu, and hiding it twice fails.
type menuEntryApplier struct {
	entry menuEntry
	shown bool
}

// newMenuEntryApplier wraps an entry that was just added, so is shown.
func newMenuEntryApplier(entry menuEntry) *menuEntryApplier {
	return &menuEntryApplier{entry: entry, shown: true}
}

// apply is called under the TrayItem's lock, so calls never overlap.
func (a *menuEntryApplier) apply(title string, visible, enabled bool) {
	if !visible {
		if a.shown {
			a.entry.Hide()
			a.shown = false
		}
		return
	}
	a.entry.SetTitle(title)
	if enabled {
		a.entry.Enable()
	} else {
		a.entry.Disable()
	}
	if !a.shown {
		a.entry.Show()
		a.shown = true
	}
}
