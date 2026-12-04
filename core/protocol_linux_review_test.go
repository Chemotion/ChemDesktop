//go:build linux

package core

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// linuxProtocolEnv isolates the XDG directories and returns the mimeapps.list
// path, the user applications directory and a fake ChemDesktop binary.
func linuxProtocolEnv(t *testing.T) (mimePath, appsDir, exe string) {
	t.Helper()
	root := t.TempDir()
	t.Setenv("TMPDIR", filepath.Join(root, "tmp"))
	t.Setenv("XDG_DATA_HOME", filepath.Join(root, "share"))
	t.Setenv("XDG_DATA_DIRS", filepath.Join(root, "sysshare"))
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(root, "config"))
	t.Setenv("CHEMDESKTOP_NO_REGISTER", "")
	origSys := systemDesktopPath
	systemDesktopPath = filepath.Join(root, "nonexistent-system.desktop")
	t.Cleanup(func() { systemDesktopPath = origSys })

	appsDir = filepath.Join(root, "share", "applications")
	mimePath = filepath.Join(root, "config", "mimeapps.list")
	exe = filepath.Join(root, "bin", "chemdesktop")
	for _, d := range []string{appsDir, filepath.Dir(mimePath), filepath.Dir(exe)} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(exe, []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	return mimePath, appsDir, exe
}

func readString(t *testing.T, path string) string {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// Another application set as the chemotion:// handler is kept unless the
// registration is forced; unregistering removes only ChemDesktop.
func TestLinuxKeepsAnotherApplicationsHandler(t *testing.T) {
	mimePath, appsDir, exe := linuxProtocolEnv(t)
	if err := os.WriteFile(filepath.Join(appsDir, "other-client.desktop"), []byte("[Desktop Entry]\nExec=other %u\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	orig := "[Default Applications]\nx-scheme-handler/chemotion=other-client.desktop\n"
	if err := os.WriteFile(mimePath, []byte(orig), 0o644); err != nil {
		t.Fatal(err)
	}

	st, err := EnsureProtocolRegistered(exe, false)
	if err != nil || st.Action != "skipped_existing_other" {
		t.Fatalf("register = (%+v, %v); want skipped_existing_other", st, err)
	}
	if got := readString(t, mimePath); got != orig {
		t.Fatalf("mimeapps.list changed without force:\n%s", got)
	}

	if st, err = EnsureProtocolRegistered(exe, true); err != nil || st.Action != "registered" {
		t.Fatalf("forced register = (%+v, %v)", st, err)
	}
	if got := readString(t, mimePath); !strings.Contains(got, "x-scheme-handler/chemotion=chemdesktop.desktop;other-client.desktop;\n") {
		t.Fatalf("forced register should put ChemDesktop first and keep the other handler:\n%s", got)
	}

	if _, err := UnregisterProtocol(); err != nil {
		t.Fatal(err)
	}
	if got := readString(t, mimePath); !strings.Contains(got, "x-scheme-handler/chemotion=other-client.desktop\n") || strings.Contains(got, "chemdesktop.desktop") {
		t.Fatalf("unregister should leave only the other handler:\n%s", got)
	}
}

// A handler whose desktop file is not installed anywhere is not a valid handler,
// so ChemDesktop takes over.
func TestLinuxReplacesAMissingHandler(t *testing.T) {
	mimePath, _, exe := linuxProtocolEnv(t)
	if err := os.WriteFile(mimePath, []byte("[Default Applications]\nx-scheme-handler/chemotion=uninstalled.desktop\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if st, err := EnsureProtocolRegistered(exe, false); err != nil || st.Action != "registered" {
		t.Fatalf("register = (%+v, %v); want registered", st, err)
	}
	if !hasMimeHandlerRegistered(readString(t, mimePath)) {
		t.Fatalf("ChemDesktop not the handler:\n%s", readString(t, mimePath))
	}
}

// The list form "chemdesktop.desktop;" counts as registered, so nothing is
// rewritten at the next start.
func TestLinuxListFormCountsAsRegistered(t *testing.T) {
	mimePath, _, exe := linuxProtocolEnv(t)
	if st, err := EnsureProtocolRegistered(exe, false); err != nil || st.Action != "registered" {
		t.Fatalf("register = (%+v, %v)", st, err)
	}
	listForm := "[Default Applications]\nx-scheme-handler/chemotion=chemdesktop.desktop;other-client.desktop;\n"
	if err := os.WriteFile(mimePath, []byte(listForm), 0o644); err != nil {
		t.Fatal(err)
	}
	if st, err := EnsureProtocolRegistered(exe, false); err != nil || st.Action != "already_registered" {
		t.Fatalf("second start = (%+v, %v); want already_registered", st, err)
	}
	if got := readString(t, mimePath); got != listForm {
		t.Fatalf("mimeapps.list rewritten:\n%s", got)
	}
}

// A symlinked mimeapps.list (dotfiles) stays a symlink; the change goes to its target.
func TestLinuxRegistrationWritesThroughSymlinks(t *testing.T) {
	mimePath, _, exe := linuxProtocolEnv(t)
	target := filepath.Join(t.TempDir(), "dotfiles", "mimeapps.list")
	if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(target, []byte("[Default Applications]\ntext/plain=gedit.desktop\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(target, mimePath); err != nil {
		t.Fatal(err)
	}

	if st, err := EnsureProtocolRegistered(exe, false); err != nil || st.Action != "registered" {
		t.Fatalf("register = (%+v, %v)", st, err)
	}
	if fi, err := os.Lstat(mimePath); err != nil || fi.Mode()&os.ModeSymlink == 0 {
		t.Fatalf("mimeapps.list is no longer a symlink (err %v)", err)
	}
	if got := readString(t, target); !strings.Contains(got, "text/plain=gedit.desktop") || !hasMimeHandlerRegistered(got) {
		t.Fatalf("symlink target not updated:\n%s", got)
	}
}

// Exec quoting follows the Desktop Entry spec and reads back to the same path,
// so unusual install paths neither break the handler nor re-register each start.
func TestDesktopExecQuotingRoundTrips(t *testing.T) {
	paths := []string{
		"/opt/chemdesktop/chemdesktop",
		"/home/u/my apps/chemdesktop",
		"/home/u/100%/chemdesktop",
		`/home/u/a"b/chemdesktop`,
		"/home/u/$HOME/chemdesktop",
		"/home/u/`x`/chemdesktop",
		`/home/u/back\slash/chemdesktop`,
	}
	for _, p := range paths {
		execLine := parseDesktopExecLine(formatLinuxDesktopEntry(p))
		if got := desktopExecProgram(execLine); got != p {
			t.Errorf("round trip of %q: Exec=%s gives %q", p, execLine, got)
		}
		if strings.Contains(strings.ReplaceAll(execLine, "%%", ""), "%/") {
			t.Errorf("Exec=%s has an undoubled %%", execLine)
		}
	}
	if got := parseDesktopExecLine(formatLinuxDesktopEntry("/a/100%/x")); got != `"/a/100%%/x" %u` {
		t.Errorf("Exec for a %% path = %s", got)
	}
	// Desktop files written by earlier versions escaped only '"'.
	if got := desktopExecProgram(`"/a/\"b\"/x" %u`); got != `/a/"b"/x` {
		t.Errorf("old-style Exec gives %q", got)
	}
	// The packaged desktop file is not quoted.
	if got := desktopExecProgram("/usr/bin/chemdesktop %U"); got != "/usr/bin/chemdesktop" {
		t.Errorf("unquoted Exec gives %q", got)
	}

	// Registered at an unusual path, the next start finds it registered.
	_, _, exe := linuxProtocolEnv(t)
	odd := filepath.Join(filepath.Dir(exe), "100% $x", "chemdesktop")
	if err := os.MkdirAll(filepath.Dir(odd), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(odd, []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	if st, err := EnsureProtocolRegistered(odd, false); err != nil || st.Action != "registered" {
		t.Fatalf("register = (%+v, %v)", st, err)
	}
	if st, err := EnsureProtocolRegistered(odd, false); err != nil || st.Action != "already_registered" {
		t.Fatalf("second start = (%+v, %v); want already_registered", st, err)
	}
}
