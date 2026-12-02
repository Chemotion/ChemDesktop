//go:build !darwin || cgo

package core

import (
	"context"
	"runtime"
	"sync"

	"fyne.io/systray"
)

type traySlotState struct {
	title   string
	visible bool
}

type trayManager struct {
	mu    sync.Mutex
	ready bool
	items map[string]*systray.MenuItem
	pend  map[string]traySlotState
}

func newTrayManager() *trayManager {
	return &trayManager{
		items: make(map[string]*systray.MenuItem),
		pend:  make(map[string]traySlotState),
	}
}

func (tm *trayManager) UpdateItem(id, title string, visible bool) {
	if tm == nil || id == "" {
		return
	}
	tm.mu.Lock()
	tm.pend[id] = traySlotState{title: title, visible: visible}
	item, ok := tm.items[id]
	ready := tm.ready
	tm.mu.Unlock()

	if !ready || !ok || item == nil {
		return
	}
	if title != "" {
		item.SetTitle(title)
	}
	if visible {
		item.Show()
	} else {
		item.Hide()
	}
}

func runTray(ctx context.Context, cfg TrayConfig, mgr *trayManager) {
	onReady := func() {
		if icon := TrayIconBytes(cfg.AssetsFS, runtime.GOOS); len(icon) > 0 {
			systray.SetIcon(icon)
		}
		systray.SetTooltip("ChemDesktop")
		systray.SetOnTapped(func() {
			if cfg.OpenApp != nil {
				cfg.OpenApp()
			}
		})

		mOpen := systray.AddMenuItem("Open ChemDesktop", "Open the ChemDesktop dashboard in your browser")
		if len(cfg.ModuleActs) > 0 {
			systray.AddSeparator()
		}

		// Pre-allocate all module tray slots up front (dynamic add/remove is unreliable on SNI/macOS).
		for _, act := range cfg.ModuleActs {
			action := act
			item := systray.AddMenuItem(action.Title, action.Tooltip)

			mgr.mu.Lock()
			if pend, hasPend := mgr.pend[action.ID]; hasPend {
				if pend.title != "" {
					item.SetTitle(pend.title)
				}
				if pend.visible {
					item.Show()
				} else {
					item.Hide()
				}
			} else if action.Hidden {
				item.Hide()
			}
			mgr.items[action.ID] = item
			mgr.mu.Unlock()

			go func(mi *systray.MenuItem, fn func(context.Context)) {
				for {
					select {
					case <-ctx.Done():
						return
					case _, ok := <-mi.ClickedCh:
						if !ok {
							return
						}
						if fn != nil {
							fn(ctx)
						}
					}
				}
			}(item, action.OnClick)
		}

		systray.AddSeparator()
		mReload := systray.AddMenuItem("Reload ChemDesktop", "Restart ChemDesktop")
		mExit := systray.AddMenuItem("Quit ChemDesktop", "Quit ChemDesktop")

		mgr.mu.Lock()
		mgr.ready = true
		var flush []struct {
			item  *systray.MenuItem
			state traySlotState
		}
		for id, st := range mgr.pend {
			if it, ok := mgr.items[id]; ok && it != nil {
				flush = append(flush, struct {
					item  *systray.MenuItem
					state traySlotState
				}{item: it, state: st})
			}
		}
		mgr.pend = make(map[string]traySlotState)
		mgr.mu.Unlock()

		for _, f := range flush {
			if f.state.title != "" {
				f.item.SetTitle(f.state.title)
			}
			if f.state.visible {
				f.item.Show()
			} else {
				f.item.Hide()
			}
		}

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
				case <-mReload.ClickedCh:
					if cfg.ReloadApp != nil {
						cfg.ReloadApp()
					}
					systray.Quit()
					return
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
