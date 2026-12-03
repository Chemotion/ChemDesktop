package core

import "sync"

// TrayItem is a module's handle to one of its tray menu entries. Create it with
// NewTrayItem, set it as the TrayAction's Item, keep it in a field of the module
// and change the entry through it: a misspelt handle does not compile, where a
// misspelt string ID would silently change nothing.
//
// A TrayItem may be changed before the tray exists (or when there is none): the
// tray picks up its latest state when it starts. Safe for concurrent use.
type TrayItem struct {
	mu         sync.Mutex
	title      string
	visible    bool
	visibleSet bool
	disabled   bool
	apply      func(title string, visible, enabled bool)
}

// NewTrayItem returns a handle for one tray entry.
func NewTrayItem() *TrayItem { return &TrayItem{visible: true} }

// Show makes the entry visible. A non-empty title replaces the current one.
func (t *TrayItem) Show(title string) {
	t.update(func() {
		if title != "" {
			t.title = title
		}
		t.visible, t.visibleSet = true, true
	})
}

// Hide hides the entry.
func (t *TrayItem) Hide() {
	t.update(func() { t.visible, t.visibleSet = false, true })
}

// SetEnabled greys the entry out (false) or makes it clickable again (true).
func (t *TrayItem) SetEnabled(enabled bool) {
	t.update(func() { t.disabled = !enabled })
}

// State reports the entry as the module last set it. Title is empty until the
// module or the tray sets one.
func (t *TrayItem) State() (title string, visible, enabled bool) {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.title, t.visible, !t.disabled
}

func (t *TrayItem) update(change func()) {
	if t == nil {
		return
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	before := [3]any{t.title, t.visible, t.disabled}
	change()
	if t.apply != nil && before != [3]any{t.title, t.visible, t.disabled} {
		// Applied under the lock so that concurrent changes reach the tray in order.
		t.apply(t.title, t.visible, !t.disabled)
	}
}

// bind connects the handle to its menu entry: anything the module has not set
// yet comes from the declaring TrayAction, then apply receives the current state
// and every later change.
func (t *TrayItem) bind(act TrayAction, apply func(title string, visible, enabled bool)) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.title == "" {
		t.title = act.Title
	}
	if !t.visibleSet {
		t.visible = !act.Hidden
	}
	t.apply = apply
	apply(t.title, t.visible, !t.disabled)
}
