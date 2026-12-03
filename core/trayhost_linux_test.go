//go:build linux

package core

import (
	"context"
	"testing"
	"time"

	"github.com/godbus/dbus/v5"
)

func sessionBusOrSkip(t *testing.T) *dbus.Conn {
	t.Helper()
	conn, err := dbus.ConnectSessionBus()
	if err != nil {
		t.Skipf("no D-Bus session bus: %v", err)
	}
	t.Cleanup(func() { _ = conn.Close() })
	var hasOwner bool
	if err := conn.BusObject().Call("org.freedesktop.DBus.NameHasOwner", 0, statusNotifierWatcher).Store(&hasOwner); err != nil {
		t.Skipf("cannot query session bus: %v", err)
	}
	if hasOwner {
		t.Skip("a real tray host owns org.kde.StatusNotifierWatcher on this machine")
	}
	return conn
}

func TestWaitForTrayHostMissingReturnsOnCancel(t *testing.T) {
	sessionBusOrSkip(t)

	ctx, cancel := context.WithTimeout(context.Background(), 200*time.Millisecond)
	defer cancel()
	missingCalls := 0
	if waitForTrayHost(ctx, func() { missingCalls++ }) {
		t.Fatal("waitForTrayHost = true with no tray host; want false after ctx ends")
	}
	if missingCalls != 1 {
		t.Fatalf("onMissing called %d times; want 1", missingCalls)
	}
}

func TestWaitForTrayHostDetectsLateHost(t *testing.T) {
	conn := sessionBusOrSkip(t)

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	missing := make(chan struct{})
	result := make(chan bool, 1)
	go func() {
		result <- waitForTrayHost(ctx, func() { close(missing) })
	}()

	select {
	case <-missing:
	case <-ctx.Done():
		t.Fatal("onMissing was never called")
	}

	// Play the tray host: claim the watcher name on the session bus.
	reply, err := conn.RequestName(statusNotifierWatcher, dbus.NameFlagDoNotQueue)
	if err != nil || reply != dbus.RequestNameReplyPrimaryOwner {
		t.Skipf("cannot claim %s (reply %v): %v", statusNotifierWatcher, reply, err)
	}
	defer func() { _, _ = conn.ReleaseName(statusNotifierWatcher) }()

	select {
	case ok := <-result:
		if !ok {
			t.Fatal("waitForTrayHost = false; want true once a tray host appears")
		}
	case <-ctx.Done():
		t.Fatal("waitForTrayHost did not notice the tray host appearing")
	}
}
