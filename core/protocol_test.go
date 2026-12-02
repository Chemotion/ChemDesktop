package core

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

func TestExtractCommandExecutable(t *testing.T) {
	cases := []struct {
		cmd  string
		want string
	}{
		{`"C:\Program Files\ChemDesktop\chemdesktop.exe" "%1"`, `C:\Program Files\ChemDesktop\chemdesktop.exe`},
		{`"/usr/local/bin/Chem Desktop" %u`, `/usr/local/bin/Chem Desktop`},
		{`'/opt/chemdesktop/chemdesktop' %u`, `/opt/chemdesktop/chemdesktop`},
		{`/usr/bin/chemdesktop %u`, `/usr/bin/chemdesktop`},
		{`   `, ``},
	}

	for _, tc := range cases {
		if got := extractCommandExecutable(tc.cmd); got != tc.want {
			t.Errorf("extractCommandExecutable(%q) = %q, want %q", tc.cmd, got, tc.want)
		}
	}
}

func TestIsTempOrTestExecutable(t *testing.T) {
	tmpExe := filepath.Join(os.TempDir(), "go-build123", "exe", "chemdesktop")
	if !isTempOrTestExecutable(tmpExe) {
		t.Errorf("expected temp exe %q flagged as dev/temp binary", tmpExe)
	}
	if !isTempOrTestExecutable("/home/user/project/core.test") {
		t.Error("expected .test binary flagged")
	}
	if !isTempOrTestExecutable(`C:\Users\dev\core.test.exe`) {
		t.Error("expected .test.exe binary flagged")
	}
	var stableExe string
	if runtime.GOOS == "windows" {
		stableExe = `C:\Users\alice\AppData\Local\ChemDesktop\chemdesktop.exe`
	} else {
		stableExe = "/usr/bin/chemdesktop"
	}
	if isTempOrTestExecutable(stableExe) {
		t.Errorf("expected installed exe %q NOT flagged as temp binary", stableExe)
	}
}

func TestEnsureProtocolRegisteredDisabledEnv(t *testing.T) {
	t.Setenv("CHEMDESKTOP_NO_REGISTER", "1")
	st, err := EnsureProtocolRegistered("/usr/bin/chemdesktop", false)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if st.Action != "skipped_disabled" {
		t.Fatalf("expected skipped_disabled, got %+v", st)
	}
}
