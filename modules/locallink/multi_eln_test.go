package locallink

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Chemotion/ChemDesktop/core/config"
	"github.com/Chemotion/ChemDesktop/modules/locallink/db"
)

// fileELN serves one download (always named spectrum.dx) and records uploads.
type fileELN struct {
	srv      *httptest.Server
	content  string
	mu       sync.Mutex
	uploaded []string
}

func newFileELN(t *testing.T, content string) *fileELN {
	t.Helper()
	e := &fileELN{content: content}
	e.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.Method {
		case http.MethodGet:
			w.Header().Set("Content-Disposition", `attachment; filename="spectrum.dx"`)
			_, _ = w.Write([]byte(e.content))
		case http.MethodPost:
			f, _, err := r.FormFile("file")
			if err != nil {
				w.WriteHeader(http.StatusBadRequest)
				return
			}
			defer f.Close()
			b, _ := io.ReadAll(f)
			e.mu.Lock()
			e.uploaded = append(e.uploaded, string(b))
			e.mu.Unlock()
			w.WriteHeader(http.StatusOK)
		}
	}))
	t.Cleanup(e.srv.Close)
	return e
}

func (e *fileELN) uploads() []string {
	e.mu.Lock()
	defer e.mu.Unlock()
	return append([]string(nil), e.uploaded...)
}

func useNoopHandler(t *testing.T, ext string) {
	t.Helper()
	var h config.FileHandler
	if runtime.GOOS == "windows" {
		comspec := os.Getenv("COMSPEC")
		if strings.TrimSpace(comspec) == "" {
			comspec = "cmd.exe"
		}
		h = config.FileHandler{Executable: comspec, Args: []string{"/c", "rem"}}
	} else {
		noop := filepath.Join(t.TempDir(), "noop.sh")
		if err := os.WriteFile(noop, []byte("#!/bin/sh\nexit 0\n"), 0755); err != nil {
			t.Fatal(err)
		}
		h = config.FileHandler{Executable: noop}
	}
	if _, _, err := config.SetFileHandler(ext, h); err != nil {
		t.Fatal(err)
	}
}

func waitForDownloads(t *testing.T, n int) []db.DownloadModel {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for {
		list, err := db.LoadDownloads()
		if err == nil && len(list) == n {
			return list
		}
		if time.Now().After(deadline) {
			t.Fatalf("expected %d downloads, have %d (err %v)", n, len(list), err)
		}
		time.Sleep(20 * time.Millisecond)
	}
}

// Files with the same name from two ELNs land in separate per-ELN folders, are
// listed under their own ELN, and each edit uploads back to the ELN it came from.
func TestFilesFromMultipleELNs(t *testing.T) {
	mod, host, mux := initTestModuleEnv(t)
	useNoopHandler(t, ".dx")

	elnA := newFileELN(t, "spectrum from A")
	elnB := newFileELN(t, "spectrum from B")

	for _, e := range []*fileELN{elnA, elnB} {
		q := url.Values{"url": {e.srv.URL + "/api/v1/tpas/tok-" + e.content[len(e.content)-1:]}, "path": {"sample/1"}}
		if err := mod.HandleDeepLink(context.Background(), "open", q, "chemotion://locallink/open?"+q.Encode()); err != nil {
			t.Fatalf("deep link for %s: %v", e.srv.URL, err)
		}
	}
	list := waitForDownloads(t, 2)
	// The downloads are recorded before their goroutines release the transfer
	// lock; an upload started in between gets 409 "Another transfer is already
	// in progress" (seen on slow Windows runners).
	mod.wg.Wait()

	byOrigin := map[string]db.DownloadModel{}
	for _, d := range list {
		byOrigin[d.Origin] = d
	}
	if len(byOrigin) != 2 {
		t.Fatalf("both downloads recorded under one ELN: %+v", list)
	}
	wantContent := map[string]string{
		strings.TrimPrefix(elnA.srv.URL, "http://"): elnA.content,
		strings.TrimPrefix(elnB.srv.URL, "http://"): elnB.content,
	}
	dirs := map[string]bool{}
	for _, d := range list {
		got, err := os.ReadFile(d.FilePath)
		if err != nil {
			t.Fatal(err)
		}
		if want, ok := wantContent[d.Origin]; !ok || string(got) != want {
			t.Fatalf("%s (origin %q) holds %q, want %q", d.FilePath, d.Origin, got, want)
		}
		dirs[filepath.Dir(filepath.Dir(d.FilePath))] = true // <download dir>/<eln>/sample/1/spectrum.dx -> per-ELN part
	}
	if len(dirs) != 2 {
		t.Fatalf("same-named files from two ELNs share a folder: %v", dirs)
	}

	groups := GroupDownloads(list)
	if len(groups) != 2 {
		t.Fatalf("file list shows %d ELN groups, want 2: %+v", len(groups), groups)
	}

	// Edit both copies, upload everything, keep local copies.
	for _, d := range list {
		if err := os.WriteFile(d.FilePath, []byte("edited "+d.Origin), 0644); err != nil {
			t.Fatal(err)
		}
	}
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, newLocalReq(http.MethodPost, "/api/modules/locallink/upload-all?role=keep", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("upload-all: %d %s", rec.Code, rec.Body.String())
	}
	if !host.waitForStatus(t, "uploaded successfully", 5*time.Second) {
		t.Fatalf("upload timed out; status=%q", host.StatusSnapshot().StatusText)
	}
	for _, e := range []*fileELN{elnA, elnB} {
		origin := strings.TrimPrefix(e.srv.URL, "http://")
		ups := e.uploads()
		if len(ups) != 1 || ups[0] != "edited "+origin {
			t.Fatalf("ELN %s received uploads %q, want only its own edited file", origin, ups)
		}
	}
}
