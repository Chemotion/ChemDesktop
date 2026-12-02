//go:build darwin && !cgo

package core

import (
	"context"
	"fmt"
)

type trayManager struct{}

func newTrayManager() *trayManager {
	return &trayManager{}
}

func (tm *trayManager) UpdateItem(string, string, bool) {}

// runTray provides a trayless fallback when macOS binaries are built with CGO_ENABLED=0
// (fyne.io/systray requires CGO for macOS AppKit NSStatusBar bindings).
func runTray(ctx context.Context, _ TrayConfig, _ *trayManager) {
	fmt.Println("System tray unavailable in CGO_ENABLED=0 macOS build; running without tray (Ctrl+C to exit).")
	<-ctx.Done()
}
