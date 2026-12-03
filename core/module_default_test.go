package core

import (
	"testing"

	"github.com/Chemotion/ChemDesktop/core/config"
)

type defaultOffStub struct{ stubModule }

func (d *defaultOffStub) DefaultOff() bool { return true }

func TestDefaultOffModuleNeedsConfigToRun(t *testing.T) {
	enabled := func() map[string]bool {
		h := NewHost(HostConfig{})
		if err := h.RegisterModule(&stubModule{meta: ModuleMeta{ID: "plain"}}); err != nil {
			t.Fatal(err)
		}
		if err := h.RegisterModule(&defaultOffStub{stubModule{meta: ModuleMeta{ID: "later"}}}); err != nil {
			t.Fatal(err)
		}
		out := map[string]bool{}
		for _, m := range h.ModuleMetas() {
			out[m.ID] = m.Enabled
		}
		if n := len(h.activeModules()); n != map[bool]int{true: 2, false: 1}[out["later"]] {
			t.Fatalf("activeModules = %d with enabled %v", n, out)
		}
		return out
	}

	setupTestHostEnv(t)
	if got := enabled(); !got["plain"] || got["later"] {
		t.Fatalf("defaults: %v; want plain on, later off", got)
	}
	if err := config.SetModuleEnabled("later", true); err != nil {
		t.Fatal(err)
	}
	if got := enabled(); !got["later"] {
		t.Fatalf("after enabling in config: %v; want later on", got)
	}
}
