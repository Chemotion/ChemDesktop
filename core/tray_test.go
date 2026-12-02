package core

import (
	"bytes"
	"os"
	"testing"
)

func TestParseCLIArgs(t *testing.T) {
	cases := []struct {
		name        string
		args        []string
		wantURI     string
		wantCA      string
		wantNoTray  bool
		wantVersion bool
	}{
		{name: "empty", args: nil},
		{
			name:    "chemotion deep link",
			args:    []string{"chemotion://open?url=https%3A%2F%2Fx.net%2Fapi%2Ftok&path=project%2F1"},
			wantURI: "chemotion://open?url=https%3A%2F%2Fx.net%2Fapi%2Ftok&path=project%2F1",
		},
		{
			name:        "flags mixed with uri",
			args:        []string{"--no-tray", "--ca-cert", "/etc/ssl/lab.pem", "chemotion://notifications/pair?origin=https%3A%2F%2Feln.org&token=abc", "--version"},
			wantURI:     "chemotion://notifications/pair?origin=https%3A%2F%2Feln.org&token=abc",
			wantCA:      "/etc/ssl/lab.pem",
			wantNoTray:  true,
			wantVersion: true,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			gotURI, gotCA, gotNoTray, gotVer := ParseCLIArgs(tc.args)
			if gotURI != tc.wantURI || gotCA != tc.wantCA || gotNoTray != tc.wantNoTray || gotVer != tc.wantVersion {
				t.Errorf("got (%q, %q, noTray=%t, ver=%t), want (%q, %q, noTray=%t, ver=%t)",
					gotURI, gotCA, gotNoTray, gotVer,
					tc.wantURI, tc.wantCA, tc.wantNoTray, tc.wantVersion)
			}
		})
	}
}

func TestTrayIconBytes(t *testing.T) {
	rootFS := os.DirFS("..")
	winIcon := TrayIconBytes(rootFS, "windows")
	if len(winIcon) < 4 || !bytes.Equal(winIcon[:4], []byte{0x00, 0x00, 0x01, 0x00}) {
		t.Errorf("expected windows tray icon ICO, got %d bytes", len(winIcon))
	}

	pngSig := []byte{0x89, 'P', 'N', 'G'}
	for _, goos := range []string{"linux", "darwin"} {
		icon := TrayIconBytes(rootFS, goos)
		if len(icon) < 4 || !bytes.Equal(icon[:4], pngSig) {
			t.Errorf("expected %s tray icon PNG, got %d bytes", goos, len(icon))
		}
	}
}

func TestShouldDisableTray(t *testing.T) {
	mapEnv := func(m map[string]string) func(string) string {
		return func(k string) string { return m[k] }
	}

	cases := []struct {
		name   string
		noTray bool
		goos   string
		env    map[string]string
		want   bool
	}{
		{name: "explicit flag", noTray: true, goos: "darwin", env: map[string]string{}, want: true},
		{name: "env 1", goos: "windows", env: map[string]string{"CHEMDESKTOP_NO_TRAY": "1"}, want: true},
		{name: "env true", goos: "linux", env: map[string]string{"CHEMDESKTOP_NO_TRAY": "TRUE", "DBUS_SESSION_BUS_ADDRESS": "unix:path=/run/user/1000/bus"}, want: true},
		{name: "headless linux", goos: "linux", env: map[string]string{}, want: true},
		{name: "linux dbus", goos: "linux", env: map[string]string{"DBUS_SESSION_BUS_ADDRESS": "unix:path=/run/user/1000/bus"}, want: false},
		{name: "linux wayland", goos: "linux", env: map[string]string{"WAYLAND_DISPLAY": "wayland-0"}, want: false},
		{name: "darwin enabled", goos: "darwin", env: map[string]string{}, want: false},
		{name: "windows enabled", goos: "windows", env: map[string]string{}, want: false},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := ShouldDisableTray(tc.noTray, tc.goos, mapEnv(tc.env)); got != tc.want {
				t.Errorf("got %t, want %t", got, tc.want)
			}
		})
	}
}
