package core

import (
	"bytes"
	"encoding/binary"
	"image"
	"image/color"
	"image/png"
	"os"
	"strings"
	"testing"
	"testing/fstest"
)

func TestTrayItemBindAppliesDeclaredThenModuleState(t *testing.T) {
	type state struct {
		title            string
		visible, enabled bool
	}
	var got []state
	apply := func(title string, visible, enabled bool) { got = append(got, state{title, visible, enabled}) }

	// Untouched: the declared title and Hidden apply.
	it := NewTrayItem()
	it.bind(TrayAction{Title: "Declared", Hidden: true}, apply)
	if want := (state{"Declared", false, true}); len(got) != 1 || got[0] != want {
		t.Fatalf("bind applied %+v; want [%+v]", got, want)
	}

	// Changed before the tray existed: the module's state wins.
	got = nil
	it = NewTrayItem()
	it.Show("Runtime")
	it.SetEnabled(false)
	it.bind(TrayAction{Title: "Declared", Hidden: true}, apply)
	if want := (state{"Runtime", true, false}); len(got) != 1 || got[0] != want {
		t.Fatalf("bind applied %+v; want [%+v]", got, want)
	}

	// After binding, only real changes reach the tray.
	got = nil
	it.Show("Runtime")
	it.SetEnabled(false)
	it.Hide()
	it.Show("") // keeps the title
	if want := []state{{"Runtime", false, false}, {"Runtime", true, false}}; len(got) != 2 || got[0] != want[0] || got[1] != want[1] {
		t.Fatalf("updates = %+v; want %+v", got, want)
	}

	var nilItem *TrayItem
	nilItem.Show("x") // must not panic
}

func TestHostTrayLookListsAttentionAndTask(t *testing.T) {
	h := NewHost(HostConfig{})
	tip, alert := h.trayLookLocked()
	if tip != "ChemDesktop" || alert {
		t.Fatalf("idle look = %q alert=%v", tip, alert)
	}

	h.SetAttention("b.second", "2 unread notifications")
	h.SetAttention("a.first", "1 edited file to upload")
	h.SetStatus("Uploading File...", 40, "", true)
	tip, alert = h.trayLookLocked()
	want := "ChemDesktop\nUploading File... (40%)\n1 edited file to upload\n2 unread notifications"
	if tip != want || !alert {
		t.Fatalf("look = %q alert=%v; want %q alert=true", tip, alert, want)
	}

	h.SetStatus("Done", 100, "", false)
	h.SetAttention("a.first", "")
	h.SetAttention("b.second", " ")
	if tip, alert = h.trayLookLocked(); tip != "ChemDesktop" || alert {
		t.Fatalf("cleared look = %q alert=%v", tip, alert)
	}

	h.SetAttention("long", strings.Repeat("x", 300))
	if tip, _ = h.trayLookLocked(); len([]rune(tip)) != trayTooltipMax || !strings.HasSuffix(tip, "…") {
		t.Fatalf("long tooltip not truncated to %d runes: %d", trayTooltipMax, len([]rune(tip)))
	}
}

func testIconFS(t *testing.T) fstest.MapFS {
	t.Helper()
	data, err := os.ReadFile("../assets/icon.png")
	if err != nil {
		t.Skipf("no app icon: %v", err)
	}
	return fstest.MapFS{"assets/icon.png": &fstest.MapFile{Data: data}}
}

func TestTrayAlertIconPNG(t *testing.T) {
	fsys := testIconFS(t)
	data := TrayAlertIconBytes(fsys, "linux")
	img, err := png.Decode(bytes.NewReader(data))
	if err != nil {
		t.Fatalf("alert icon is not a PNG: %v", err)
	}
	b := img.Bounds()
	// The dot sits in the lower right corner; the upper left is untouched.
	r := float64(b.Dx()) * 0.25
	cx, cy := b.Dx()-int(r)-1, b.Dy()-int(r)-1
	if c := color.RGBAModel.Convert(img.At(cx, cy)).(color.RGBA); c != trayAlertColor {
		t.Fatalf("dot centre = %v; want %v", c, trayAlertColor)
	}
	orig, _ := png.Decode(bytes.NewReader(fsys["assets/icon.png"].Data))
	if a, o := color.RGBAModel.Convert(img.At(2, 2)), color.RGBAModel.Convert(orig.At(2, 2)); a != o {
		t.Fatalf("corner pixel changed: %v -> %v", o, a)
	}
}

func TestTrayAlertIconICO(t *testing.T) {
	data := TrayAlertIconBytes(testIconFS(t), "windows")
	if len(data) < 6+16+40 {
		t.Fatalf("ICO too short: %d bytes", len(data))
	}
	var dir struct{ Reserved, Type, Count uint16 }
	var entry struct {
		W, H, Colors, Reserved uint8
		Planes, BPP            uint16
		Size, Offset           uint32
	}
	rd := bytes.NewReader(data)
	_ = binary.Read(rd, binary.LittleEndian, &dir)
	_ = binary.Read(rd, binary.LittleEndian, &entry)
	if dir.Type != 1 || dir.Count != 1 || entry.BPP != 32 || int(entry.Offset)+int(entry.Size) != len(data) {
		t.Fatalf("bad ICO header: dir=%+v entry=%+v len=%d", dir, entry, len(data))
	}
	var bih struct {
		Size          uint32
		Width, Height int32
	}
	_ = binary.Read(bytes.NewReader(data[entry.Offset:]), binary.LittleEndian, &bih)
	if bih.Size != 40 || int(bih.Width) != int(entry.W) || int(bih.Height) != 2*int(entry.H) {
		t.Fatalf("bad bitmap header: %+v entry=%+v", bih, entry)
	}
}

func TestWithAlertDotKeepsSize(t *testing.T) {
	src := image.NewRGBA(image.Rect(10, 10, 42, 42)) // non-zero origin
	out := withAlertDot(src)
	if out.Bounds() != image.Rect(0, 0, 32, 32) {
		t.Fatalf("bounds = %v", out.Bounds())
	}
}
