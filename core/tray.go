package core

import (
	"io/fs"
	"strings"
)

type TrayConfig struct {
	AssetsFS   fs.FS
	OpenApp    func()
	ModuleActs []TrayAction
	ReloadApp  func()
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
