package notifications

import (
	"fmt"
	"net/http"
	"strings"
	"testing"

	"github.com/Chemotion/ChemDesktop/core/config"
)

func TestTrayUnreadEntryFollowsReadState(t *testing.T) {
	mod, host, mux := initNotifEnv(t)

	mod.refreshTray()
	if _, visible, _ := mod.tray.unread.State(); visible {
		t.Fatal("unread entry visible with no notifications")
	}

	if _, err := mod.store.Merge("p1", "ELN A", "https://a.example.org", []IncomingItem{
		{ID: "1", Title: "one"}, {ID: "2", Title: "two"},
	}); err != nil {
		t.Fatal(err)
	}
	mod.refreshUnreadTray()
	if title, visible, _ := mod.tray.unread.State(); !visible || title != "2 unread notifications" {
		t.Fatalf("unread entry = %q visible=%v; want 2 unread", title, visible)
	}
	if got := host.attentionFor(attentionUnread); got != "2 unread notifications" {
		t.Fatalf("unread attention = %q", got)
	}

	if rec := doJSONReq(t, mux, http.MethodPost, "/api/modules/notifications/ack", map[string]string{"id": "1", "profileId": "p1"}); rec.Code != http.StatusOK {
		t.Fatalf("ack one: %d", rec.Code)
	}
	if title, _, _ := mod.tray.unread.State(); title != "1 unread notification" {
		t.Fatalf("after one ack, unread entry = %q", title)
	}

	if rec := doJSONReq(t, mux, http.MethodPost, "/api/modules/notifications/ack", map[string]bool{"all": true}); rec.Code != http.StatusOK {
		t.Fatalf("ack all: %d", rec.Code)
	}
	if _, visible, _ := mod.tray.unread.State(); visible {
		t.Fatal("unread entry still visible after marking all read")
	}
	if got := host.attentionFor(attentionUnread); got != "" {
		t.Fatalf("unread attention not cleared: %q", got)
	}
}

func TestTrayReconnectOverflowOpensTab(t *testing.T) {
	mod, host, _ := initNotifEnv(t)

	total := maxReconnectSlots + 2
	for i := 0; i < total; i++ {
		if _, err := config.UpsertNotificationProfile(config.NotificationProfile{
			ID: fmt.Sprintf("e%d", i), Name: fmt.Sprintf("ELN %d", i),
			Origin: fmt.Sprintf("https://eln%d.example.org", i), Status: "expired",
		}); err != nil {
			t.Fatal(err)
		}
	}
	mod.refreshReconnectTray()

	if title, visible, _ := mod.tray.reconnectMenu.State(); !visible || title != fmt.Sprintf("Reconnect %d ELNs", total) {
		t.Fatalf("submenu = %q visible=%v", title, visible)
	}
	last := mod.tray.slots[maxReconnectSlots-1]
	if title, visible, _ := last.State(); !visible || !strings.HasPrefix(title, "3 more") {
		t.Fatalf("overflow slot = %q visible=%v; want \"3 more …\"", title, visible)
	}
	mod.openReconnectSlot(maxReconnectSlots - 1)
	if got := host.openedURLs[len(host.openedURLs)-1]; got != host.BaseURL()+"/#notifications" {
		t.Fatalf("overflow slot opened %q; want the Notifications tab", got)
	}
	mod.openReconnectSlot(0)
	if got := host.openedURLs[len(host.openedURLs)-1]; !strings.HasPrefix(got, "https://eln") {
		t.Fatalf("slot 0 opened %q; want an ELN pairing page", got)
	}
}

func TestReconnectSlotTitleShowsAccount(t *testing.T) {
	if got := reconnectSlotTitle(config.NotificationProfile{Name: "ELN", Account: "alice"}); got != "ELN (alice)" {
		t.Fatalf("got %q", got)
	}
	if got := reconnectSlotTitle(config.NotificationProfile{Name: "ELN"}); got != "ELN" {
		t.Fatalf("got %q", got)
	}
}
