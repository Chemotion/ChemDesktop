//go:build linux

package core

import (
	"context"

	"github.com/godbus/dbus/v5"
)

// statusNotifierWatcher is the D-Bus name a Linux tray host (KDE, XFCE, GNOME with
// the AppIndicator extension, ...) owns. fyne.io/systray registers its icon with it.
const statusNotifierWatcher = "org.kde.StatusNotifierWatcher"

// waitForTrayHost reports whether a system tray host is available. If none is,
// it calls onMissing once and blocks until one appears (true) or ctx ends (false).
// This covers WSLg and stock GNOME, which offer a display and a session bus but
// no tray, and autostart races where ChemDesktop starts before the desktop panel.
// If the session bus cannot be queried it returns true and leaves the outcome to
// the tray library, as before this check existed.
func waitForTrayHost(ctx context.Context, onMissing func()) bool {
	conn, err := dbus.ConnectSessionBus()
	if err != nil {
		return true
	}
	defer conn.Close()

	// Subscribe before checking, so a host that starts in between is not missed.
	if err := conn.AddMatchSignal(
		dbus.WithMatchObjectPath("/org/freedesktop/DBus"),
		dbus.WithMatchInterface("org.freedesktop.DBus"),
		dbus.WithMatchSender("org.freedesktop.DBus"),
		dbus.WithMatchMember("NameOwnerChanged"),
		dbus.WithMatchArg(0, statusNotifierWatcher),
	); err != nil {
		return true
	}
	signals := make(chan *dbus.Signal, 4)
	conn.Signal(signals)

	var hasOwner bool
	if err := conn.BusObject().Call("org.freedesktop.DBus.NameHasOwner", 0, statusNotifierWatcher).Store(&hasOwner); err != nil {
		return true
	}
	if hasOwner {
		return true
	}

	if onMissing != nil {
		onMissing()
	}
	for {
		select {
		case <-ctx.Done():
			return false
		case sig, ok := <-signals:
			if !ok {
				return false
			}
			// NameOwnerChanged(name, oldOwner, newOwner): a non-empty newOwner means it appeared.
			if len(sig.Body) == 3 {
				if newOwner, _ := sig.Body[2].(string); newOwner != "" {
					return true
				}
			}
		}
	}
}
