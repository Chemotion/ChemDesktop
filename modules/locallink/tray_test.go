package locallink

import (
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/Chemotion/ChemDesktop/modules/locallink/db"
)

func TestTrayUploadEntryFollowsEditedFiles(t *testing.T) {
	mod, host, _ := initTestModuleEnv(t)

	acts := mod.TrayActions()
	if len(acts) != 1 || acts[0].Item != mod.trayUpload || !acts[0].Hidden || len(acts[0].Children) != 2 {
		t.Fatalf("TrayActions = %+v; want one hidden upload submenu with two children", acts)
	}

	file := func() string {
		t.Helper()
		p := t.TempDir() + "/f"
		if err := os.WriteFile(p, []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
		return p
	}
	add := func(id float64, edited, created, kept bool) string {
		t.Helper()
		p := file()
		if err := db.AppendDownload(db.DownloadModel{FileId: id, FileName: "f", FilePath: p,
			IsEdited: edited, IsCreated: created, IsKept: kept, Exp: time.Now().Add(time.Hour).Unix()}); err != nil {
			t.Fatal(err)
		}
		return p
	}
	check := func(wantTitle string, wantVisible, wantEnabled bool, wantAttention string) {
		t.Helper()
		title, visible, enabled := mod.trayUpload.State()
		if visible != wantVisible || enabled != wantEnabled || (wantVisible && title != wantTitle) {
			t.Fatalf("upload entry = %q visible=%v enabled=%v; want %q visible=%v enabled=%v",
				title, visible, enabled, wantTitle, wantVisible, wantEnabled)
		}
		if got := host.attentionFor(attentionUpload); got != wantAttention {
			t.Fatalf("attention = %q; want %q", got, wantAttention)
		}
	}

	mod.refreshUploadTray()
	check("", false, true, "")

	add(1, false, false, false)
	add(2, true, false, true) // kept: not uploadable
	mod.refreshUploadTray()
	check("", false, true, "")

	add(3, true, false, false)
	mod.refreshUploadTray()
	check("Upload 1 edited file", true, true, "1 edited file to upload")

	add(4, false, true, false)
	mod.refreshUploadTray()
	check("Upload 2 edited files", true, true, "2 edited files to upload")

	// A new file deleted again keeps IsCreated until the next scan, but upload
	// all skips it, so the tray does not count it.
	gone := add(6, false, true, false)
	if err := os.Remove(gone); err != nil {
		t.Fatal(err)
	}
	mod.refreshUploadTray()
	check("Upload 2 edited files", true, true, "2 edited files to upload")

	// A transfer greys the entry out until it ends.
	if !mod.tryLockTransfer() {
		t.Fatal("tryLockTransfer failed")
	}
	check("Upload 2 edited files", true, false, "2 edited files to upload")
	if mod.tryLockTransfer() {
		t.Fatal("second tryLockTransfer succeeded")
	}
	mod.unlockTransfer()
	check("Upload 2 edited files", true, true, "2 edited files to upload")

	// An edited file whose upload link has expired is not counted, but raised.
	if err := db.AppendDownload(db.DownloadModel{FileId: 5, FileName: "f", FilePath: file(),
		IsEdited: true, Exp: time.Now().Add(-time.Minute).Unix()}); err != nil {
		t.Fatal(err)
	}
	mod.refreshUploadTray()
	check("Upload 2 edited files", true, true, "2 edited files to upload")
	if got := host.attentionFor(attentionExpired); got != "1 edited file's upload link expired" {
		t.Fatalf("expired attention = %q", got)
	}

	if err := db.ClearDownloads(); err != nil {
		t.Fatal(err)
	}
	mod.refreshUploadTray()
	check("", false, true, "")
	if got := host.attentionFor(attentionExpired); got != "" {
		t.Fatalf("expired attention not cleared: %q", got)
	}
}

func TestUploadRefusesExpiredLinksWithReason(t *testing.T) {
	mod, _, _ := initTestModuleEnv(t)
	path := t.TempDir() + "/edited.txt"
	if err := os.WriteFile(path, []byte("changed"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := db.AppendDownload(db.DownloadModel{FileId: 7, FileName: "edited.txt", FilePath: path,
		FileSumOnDownload: "original", IsEdited: true, Exp: time.Now().Add(-time.Minute).Unix()}); err != nil {
		t.Fatal(err)
	}

	if got := mod.runUploadLocked("", 7, true); got != expiredUploadMessage {
		t.Fatalf("single upload = %q; want the expired-link message", got)
	}
	if got := mod.runUploadLocked("", 0, false); !strings.HasPrefix(got, "Nothing uploaded: the upload link of 1 edited file has expired") {
		t.Fatalf("upload all = %q; want the expired-link summary", got)
	}
}

// ELN answers 404 when the attachment the upload link was made for is gone;
// the user is told that, not just "Failed to upload file(s)".
func TestUploadExplainsELNRefusals(t *testing.T) {
	cases := []struct {
		status int
		body   string
		want   string
	}{
		{404, `{"error":"Record not found"}`, "Failed to upload 1 file: Chemotion ELN no longer has this file: it was deleted or replaced there. Open the file again"},
		{403, `{"error":"Invalid token"}`, "Failed to upload 1 file: Chemotion ELN no longer accepts this file's upload link (Invalid token). Open the file again"},
		{403, `{"error":"No write access to attachment"}`, "Failed to upload 1 file: you are not allowed to change this file in Chemotion ELN (No write access to attachment)."},
		{500, `<html>oops</html>`, "Failed to upload 1 file: Chemotion ELN answered 500."},
	}
	for _, tc := range cases {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(tc.status)
			_, _ = w.Write([]byte(tc.body))
		}))
		mod, _, _ := initTestModuleEnv(t)
		path := t.TempDir() + "/edited.txt"
		if err := os.WriteFile(path, []byte("changed"), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := db.AppendDownload(db.DownloadModel{FileId: 9, FileName: "edited.txt", FilePath: path,
			FileSumOnDownload: "original", IsEdited: true, Token: "aaa.bbb.ccc",
			SourceUrl: srv.URL + "/api/v1/public/third_party_apps/aaa.bbb.ccc",
			Exp:       time.Now().Add(time.Hour).Unix()}); err != nil {
			t.Fatal(err)
		}
		if got := mod.runUploadLocked("", 9, true); !strings.HasPrefix(got, tc.want) {
			t.Errorf("status %d: got %q\nwant prefix %q", tc.status, got, tc.want)
		}
		srv.Close()
	}
}
