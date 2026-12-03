//go:build !darwin || cgo

package core

import (
	"context"
	"runtime"
	"sync"

	"fyne.io/systray"
)

// trayManager carries the tray's look (tooltip and alert icon) from the host to
// the tray, holding it until the tray is ready. Menu entries are changed through
// their TrayItem handles instead.
type trayManager struct {
	mu        sync.Mutex
	ready     bool
	tooltip   string
	alert     bool
	icon      []byte
	alertIcon []byte
	shown     struct {
		tooltip string
		alert   bool
	}
}

func newTrayManager() *trayManager { return &trayManager{} }

// SetLook sets the tray tooltip and whether the icon shows the alert dot.
func (tm *trayManager) SetLook(tooltip string, alert bool) {
	if tm == nil {
		return
	}
	tm.mu.Lock()
	defer tm.mu.Unlock()
	tm.tooltip, tm.alert = tooltip, alert
	if tm.ready {
		tm.applyLocked()
	}
}

func (tm *trayManager) applyLocked() {
	if tm.tooltip != tm.shown.tooltip {
		systray.SetTooltip(tm.tooltip)
		tm.shown.tooltip = tm.tooltip
	}
	if tm.alert != tm.shown.alert {
		icon := tm.icon
		if tm.alert && len(tm.alertIcon) > 0 {
			icon = tm.alertIcon
		}
		if len(icon) > 0 {
			systray.SetIcon(icon)
		}
		tm.shown.alert = tm.alert
	}
}

// addItem creates the menu entry for act (under parent, or at the top level when
// parent is nil), binds its handle and wires its click handler. Children become
// a submenu.
func addItem(ctx context.Context, parent *systray.MenuItem, act TrayAction) {
	var item *systray.MenuItem
	if parent == nil {
		item = systray.AddMenuItem(act.Title, act.Tooltip)
	} else {
		item = parent.AddSubMenuItem(act.Title, act.Tooltip)
	}

	if len(act.Children) > 0 {
		// Children first: on Windows a submenu can only be attached to an entry
		// that is in the menu, so the parent may be hidden only afterwards.
		for _, child := range act.Children {
			child.Children = nil // one level deep
			addItem(ctx, item, child)
		}
	}

	handle := act.Item
	if handle == nil {
		handle = NewTrayItem() // static entry: only its declared state is applied
	}
	handle.bind(act, newMenuEntryApplier(item).apply)

	if len(act.Children) > 0 || act.OnClick == nil {
		return
	}
	go func(mi *systray.MenuItem, fn func(context.Context)) {
		for {
			select {
			case <-ctx.Done():
				return
			case _, ok := <-mi.ClickedCh:
				if !ok {
					return
				}
				fn(ctx)
			}
		}
	}(item, act.OnClick)
}

func runTray(ctx context.Context, cfg TrayConfig, mgr *trayManager) {
	onReady := func() {
		icon := TrayIconBytes(cfg.AssetsFS, runtime.GOOS)
		if len(icon) > 0 {
			systray.SetIcon(icon)
		}
		systray.SetTooltip("ChemDesktop")
		systray.SetOnTapped(func() {
			if cfg.OpenApp != nil {
				cfg.OpenApp()
			}
		})

		mOpen := systray.AddMenuItem("Open ChemDesktop", "Open the ChemDesktop dashboard in your browser")

		// Module entries follow directly, with no separator: most are hidden until
		// they apply, and a separator next to hidden items would leave an empty
		// gap. All are created now (dynamic add/remove is unreliable on SNI/macOS).
		for _, act := range cfg.ModuleActs {
			addItem(ctx, nil, act)
		}

		systray.AddSeparator()
		mExit := systray.AddMenuItem("Quit ChemDesktop", "Quit ChemDesktop")

		mgr.mu.Lock()
		mgr.icon = icon
		mgr.alertIcon = TrayAlertIconBytes(cfg.AssetsFS, runtime.GOOS)
		mgr.shown.tooltip = "ChemDesktop"
		mgr.ready = true
		if mgr.tooltip == "" {
			mgr.tooltip = "ChemDesktop"
		}
		mgr.applyLocked()
		mgr.mu.Unlock()

		go func() {
			for {
				select {
				case <-ctx.Done():
					systray.Quit()
					return
				case _, ok := <-mOpen.ClickedCh:
					if !ok {
						return
					}
					if cfg.OpenApp != nil {
						cfg.OpenApp()
					}
				case <-mExit.ClickedCh:
					if cfg.ExitApp != nil {
						cfg.ExitApp()
					}
					systray.Quit()
					return
				}
			}
		}()
	}

	systray.Run(onReady, func() {})
}
