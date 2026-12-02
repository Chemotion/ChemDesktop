//go:build linux

package core

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestLinuxProtocolRegistrationLifecycle(t *testing.T) {
	root := t.TempDir()
	dataHome := filepath.Join(root, "share")
	cfgHome := filepath.Join(root, "config")
	t.Setenv("TMPDIR", filepath.Join(root, "tmp"))
	t.Setenv("XDG_DATA_HOME", dataHome)
	t.Setenv("XDG_CONFIG_HOME", cfgHome)
	t.Setenv("CHEMDESKTOP_NO_REGISTER", "")

	origSys := systemDesktopPath
	systemDesktopPath = filepath.Join(root, "nonexistent-system.desktop")
	t.Cleanup(func() { systemDesktopPath = origSys })

	binDir := filepath.Join(root, "bin")
	if err := os.MkdirAll(binDir, 0755); err != nil {
		t.Fatal(err)
	}
	exeA := filepath.Join(binDir, "chemdesktop-a")
	exeB := filepath.Join(binDir, "chemdesktop-b")
	for _, p := range []string{exeA, exeB} {
		if err := os.WriteFile(p, []byte("#!/bin/sh\n"), 0755); err != nil {
			t.Fatal(err)
		}
	}

	// Pre-populate unrelated mimeapps entry to ensure we preserve it.
	mimePath := filepath.Join(cfgHome, "mimeapps.list")
	if err := os.MkdirAll(filepath.Dir(mimePath), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(mimePath, []byte("[Default Applications]\ntext/plain=gedit.desktop\n"), 0644); err != nil {
		t.Fatal(err)
	}

	// 1. Fresh registration writes .desktop and mimeapps.list cleanly.
	st, err := EnsureProtocolRegistered(exeA, false)
	if err != nil || st.Action != "registered" {
		t.Fatalf("fresh register = (%+v, err=%v), want registered", st, err)
	}
	desktopRaw, err := os.ReadFile(filepath.Join(dataHome, "applications", linuxDesktopFileName))
	if err != nil || !strings.Contains(string(desktopRaw), exeA) {
		t.Fatalf("desktop file unexpected: err=%v raw=%q", err, string(desktopRaw))
	}
	mimeRaw, err := os.ReadFile(mimePath)
	if err != nil || !strings.Contains(string(mimeRaw), "text/plain=gedit.desktop") || !strings.Contains(string(mimeRaw), "x-scheme-handler/chemotion=chemdesktop.desktop") {
		t.Fatalf("mimeapps.list unexpected: err=%v raw=%q", err, string(mimeRaw))
	}

	// 2. Second call is a no-op already_registered.
	st, err = EnsureProtocolRegistered(exeA, false)
	if err != nil || st.Action != "already_registered" {
		t.Fatalf("repeat register = (%+v, err=%v), want already_registered", st, err)
	}

	// 3. Another valid binary does NOT hijack when force=false.
	st, err = EnsureProtocolRegistered(exeB, false)
	if err != nil || st.Action != "skipped_existing_other" {
		t.Fatalf("second binary register(force=false) = (%+v, err=%v), want skipped_existing_other", st, err)
	}

	// 4. Explicit force=true switches registration to exeB.
	st, err = EnsureProtocolRegistered(exeB, true)
	if err != nil || st.Action != "registered" {
		t.Fatalf("second binary register(force=true) = (%+v, err=%v), want registered", st, err)
	}

	// 5. Removing exeB lets exeA self-heal without force=true.
	if err := os.Remove(exeB); err != nil {
		t.Fatal(err)
	}
	st, err = EnsureProtocolRegistered(exeA, false)
	if err != nil || st.Action != "registered" {
		t.Fatalf("self-heal register = (%+v, err=%v), want registered", st, err)
	}

	// 6. Unregister removes .desktop and scheme line while keeping unrelated MIME associations.
	unSt, err := UnregisterProtocol()
	if err != nil || unSt.Action != "unregistered" {
		t.Fatalf("UnregisterProtocol = (%+v, err=%v)", unSt, err)
	}
	if _, err := os.Stat(filepath.Join(dataHome, "applications", linuxDesktopFileName)); !os.IsNotExist(err) {
		t.Fatalf("expected desktop file removed, stat err=%v", err)
	}
	mimeAfter, _ := os.ReadFile(mimePath)
	if strings.Contains(string(mimeAfter), linuxMimeSchemeKey) || !strings.Contains(string(mimeAfter), "text/plain=gedit.desktop") {
		t.Fatalf("mimeapps.list after unregister unexpected: %q", string(mimeAfter))
	}
}
