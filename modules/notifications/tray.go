package notifications

import (
	"context"
	"fmt"
	"strings"
	"sync"

	"github.com/Chemotion/ChemDesktop/core"
	"github.com/Chemotion/ChemDesktop/core/config"
)

// maxReconnectSlots is how many expired ELNs the tray's Reconnect submenu lists.
// With more, the last slot opens the Notifications tab, which lists them all.
const maxReconnectSlots = 8

// Attention keys (core.HostContext.SetAttention) owned by this module.
const (
	attentionUnread    = "notifications.unread"
	attentionReconnect = "notifications.reconnect"
)

// trayState holds the module's tray handles and which ELN each Reconnect slot
// stands for. Menu entries are fixed when the tray starts, so expired ELNs are
// shown through a single entry (one ELN) or a submenu of slots (several).
type trayState struct {
	unread        *core.TrayItem
	reconnectOne  *core.TrayItem
	reconnectMenu *core.TrayItem
	slots         [maxReconnectSlots]*core.TrayItem

	mu      sync.Mutex
	targets []config.NotificationProfile // ELN behind each slot, in slot order

	// refreshMu serializes each refresh from reading the state to applying it:
	// polls run in parallel, and a refresh that read earlier must not apply last.
	refreshMu sync.Mutex
}

func newTrayState() *trayState {
	ts := &trayState{
		unread:        core.NewTrayItem(),
		reconnectOne:  core.NewTrayItem(),
		reconnectMenu: core.NewTrayItem(),
	}
	for i := range ts.slots {
		ts.slots[i] = core.NewTrayItem()
	}
	return ts
}

func (m *Module) TrayActions() []core.TrayAction {
	ts := m.tray
	slots := make([]core.TrayAction, maxReconnectSlots)
	for i := range slots {
		i := i
		slots[i] = core.TrayAction{
			Title:   "Reconnect ELN",
			Tooltip: "Re-authorize this ELN's notification token",
			Hidden:  true,
			Item:    ts.slots[i],
			OnClick: func(context.Context) { m.openReconnectSlot(i) },
		}
	}
	return []core.TrayAction{
		{
			Title:   "Unread notifications",
			Tooltip: "Show your notifications in ChemDesktop",
			Hidden:  true,
			Item:    ts.unread,
			OnClick: func(context.Context) { _ = m.host.OpenModuleTab("notifications") },
		},
		{
			Title:   "Reconnect ELN",
			Tooltip: "Re-authorize an expired Chemotion ELN notification token",
			Hidden:  true,
			Item:    ts.reconnectOne,
			OnClick: func(context.Context) { m.openReconnectSlot(0) },
		},
		{
			Title:    "Reconnect ELNs",
			Tooltip:  "Re-authorize expired Chemotion ELN notification tokens",
			Hidden:   true,
			Item:     ts.reconnectMenu,
			Children: slots,
		},
	}
}

// refreshTray brings the tray entries and attention texts in line with the
// stored notifications and profile states. Call it after anything that changes
// either.
func (m *Module) refreshTray() {
	m.refreshUnreadTray()
	m.refreshReconnectTray()
}

func (m *Module) refreshUnreadTray() {
	m.tray.refreshMu.Lock()
	defer m.tray.refreshMu.Unlock()
	items, err := m.store.List()
	if err != nil {
		return
	}
	n := 0
	for _, it := range items {
		if !it.Read {
			n++
		}
	}
	ts := m.tray
	switch n {
	case 0:
		ts.unread.Hide()
		m.host.SetAttention(attentionUnread, "")
	case 1:
		ts.unread.Show("1 unread notification")
		m.host.SetAttention(attentionUnread, "1 unread notification")
	default:
		ts.unread.Show(fmt.Sprintf("%d unread notifications", n))
		m.host.SetAttention(attentionUnread, fmt.Sprintf("%d unread notifications", n))
	}
}

func (m *Module) refreshReconnectTray() {
	m.tray.refreshMu.Lock()
	defer m.tray.refreshMu.Unlock()
	expired := expiredProfiles()
	ts := m.tray

	targets := expired
	overflow := len(expired) > maxReconnectSlots
	if overflow {
		targets = expired[:maxReconnectSlots-1]
	}

	ts.mu.Lock()
	ts.targets = append([]config.NotificationProfile(nil), targets...)
	ts.mu.Unlock()

	switch len(expired) {
	case 0:
		ts.reconnectOne.Hide()
		ts.reconnectMenu.Hide()
		m.host.SetAttention(attentionReconnect, "")
		return
	case 1:
		ts.reconnectOne.Show("Reconnect " + expired[0].Name)
		ts.reconnectMenu.Hide()
		m.host.SetAttention(attentionReconnect, expired[0].Name+" needs reconnecting")
	default:
		ts.reconnectOne.Hide()
		ts.reconnectMenu.Show(fmt.Sprintf("Reconnect %d ELNs", len(expired)))
		m.host.SetAttention(attentionReconnect, fmt.Sprintf("%d ELNs need reconnecting", len(expired)))
	}
	for i, slot := range ts.slots {
		switch {
		case i < len(targets):
			slot.Show(reconnectSlotTitle(targets[i]))
		case i == len(targets) && overflow:
			slot.Show(fmt.Sprintf("%d more in ChemDesktop…", len(expired)-len(targets)))
		default:
			slot.Hide()
		}
	}
}

// reconnectSlotTitle names an ELN in the Reconnect submenu, adding the account
// when there is one, since one ELN can be paired with several accounts.
func reconnectSlotTitle(p config.NotificationProfile) string {
	if acct := strings.TrimSpace(p.Account); acct != "" {
		return p.Name + " (" + acct + ")"
	}
	return p.Name
}

// openReconnectSlot opens the pairing page of the ELN behind Reconnect slot i, or
// the Notifications tab for the overflow slot.
func (m *Module) openReconnectSlot(i int) {
	ts := m.tray
	ts.mu.Lock()
	var target *config.NotificationProfile
	if i >= 0 && i < len(ts.targets) {
		t := ts.targets[i]
		target = &t
	}
	ts.mu.Unlock()
	if target == nil {
		_ = m.host.OpenModuleTab("notifications")
		return
	}
	_ = m.host.OpenBrowserURL(pairPageURL(*target))
}
