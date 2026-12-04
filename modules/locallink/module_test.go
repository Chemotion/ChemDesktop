package locallink

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Chemotion/ChemDesktop/core"
	"github.com/Chemotion/ChemDesktop/core/client"
	"github.com/Chemotion/ChemDesktop/core/config"
	"github.com/Chemotion/ChemDesktop/modules/locallink/db"
	"github.com/Chemotion/ChemDesktop/modules/locallink/monitor"
)

type mockHost struct {
	mu          sync.Mutex
	appDataDir  string
	tokens      config.TokenStore
	statusText  string
	progressPct float64
	progressTxt string
	processing  bool
	revision    int64
	notifs      []string
	openedURLs  []string
	attention   map[string]string
}

func newMockHost(t *testing.T) *mockHost {
	t.Helper()
	return &mockHost{
		appDataDir: config.GetAppDataDir(),
		tokens:     config.NewFileTokenStore(""),
		revision:   1,
	}
}

func (m *mockHost) AppVersion() string             { return "0.1.0" }
func (m *mockHost) BaseURL() string                { return "http://127.0.0.1:" + core.DefaultPort }
func (m *mockHost) AppDataDir() string             { return m.appDataDir }
func (m *mockHost) ModuleDataDir(id string) string { p, _ := config.GetModuleDataDir(id); return p }
func (m *mockHost) Tokens() config.TokenStore      { return m.tokens }
func (m *mockHost) HTTPClient() *http.Client       { return client.HTTPClient() }
func (m *mockHost) ClientInfo() string             { return "ChemDesktop/0.1.0" }
func (m *mockHost) RedactError(err error, secrets ...string) error {
	return client.RedactError(err, secrets...)
}
func (m *mockHost) Notify(title, message string) {
	m.mu.Lock()
	m.notifs = append(m.notifs, title)
	m.mu.Unlock()
}
func (m *mockHost) SetStatus(statusText string, progressPct float64, progressText string, isProcessing bool) {
	m.mu.Lock()
	m.statusText = statusText
	m.progressPct = progressPct
	m.progressTxt = progressText
	m.processing = isProcessing
	m.mu.Unlock()
}
func (m *mockHost) MarkUpdated() {
	m.mu.Lock()
	m.revision++
	m.mu.Unlock()
}
func (m *mockHost) StatusSnapshot() core.StatusSnapshot {
	m.mu.Lock()
	defer m.mu.Unlock()
	return core.StatusSnapshot{
		StatusText:   m.statusText,
		ProgressPct:  m.progressPct,
		ProgressText: m.progressTxt,
		IsProcessing: m.processing,
		Revision:     m.revision,
		AppVersion:   "0.1.0",
	}
}
func (m *mockHost) SetAttention(key, text string) {
	m.mu.Lock()
	if m.attention == nil {
		m.attention = make(map[string]string)
	}
	if text == "" {
		delete(m.attention, key)
	} else {
		m.attention[key] = text
	}
	m.mu.Unlock()
}
func (m *mockHost) attentionFor(key string) string {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.attention[key]
}
func (m *mockHost) OpenBrowserURL(rawURL string) error {
	m.mu.Lock()
	m.openedURLs = append(m.openedURLs, rawURL)
	m.mu.Unlock()
	return nil
}
func (m *mockHost) OpenModuleTab(moduleID string) error {
	return m.OpenBrowserURL(m.BaseURL() + "/#" + moduleID)
}

func (m *mockHost) waitForStatus(t *testing.T, substr string, timeout time.Duration) bool {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for {
		if strings.Contains(m.StatusSnapshot().StatusText, substr) {
			return true
		}
		if time.Now().After(deadline) {
			return false
		}
		time.Sleep(15 * time.Millisecond)
	}
}

func initTestModuleEnv(t *testing.T) (*Module, *mockHost, *http.ServeMux) {
	t.Helper()
	tempDir := t.TempDir()
	if runtime.GOOS == "windows" {
		t.Setenv("APPDATA", tempDir)
		t.Setenv("USERPROFILE", tempDir)
	} else {
		t.Setenv("XDG_CONFIG_HOME", tempDir)
		t.Setenv("HOME", tempDir)
	}
	_ = os.MkdirAll(config.GetDownloadDirectory(), 0755)
	host := newMockHost(t)
	mod := New(host)
	mux := http.NewServeMux()
	mod.RegisterRoutes(mux, func(fn http.HandlerFunc) http.HandlerFunc { return fn })
	t.Cleanup(func() {
		_ = db.CloseDB()
	})
	return mod, host, mux
}

func newLocalReq(method, target string, body io.Reader) *http.Request {
	req := httptest.NewRequest(method, target, body)
	req.Host = "127.0.0.1:" + core.DefaultPort
	return req
}

func TestGroupDownloads(t *testing.T) {
	items := []db.DownloadModel{
		{FileId: 1, FileName: "a.txt", FileDownloadTimeStamp: time.Now().Add(-time.Hour), Origin: "demo.org"},
		{FileId: 2, FileName: "b.txt", FileDownloadTimeStamp: time.Now(), Origin: "demo.org", Path: "subfolder"},
		{FileId: 3, FileName: "c.txt", FileDownloadTimeStamp: time.Now(), Origin: "another.org"},
	}

	grouped := GroupDownloads(items)
	if len(grouped) != 2 {
		t.Fatalf("expected 2 origin groups, got %d", len(grouped))
	}
	if grouped[0].Origin != "another.org" || len(grouped[0].Files) != 1 {
		t.Fatalf("unexpected first group: %+v", grouped[0])
	}
	if grouped[1].Origin != "demo.org" || len(grouped[1].Files) != 1 || len(grouped[1].Folders) != 1 || grouped[1].Folders[0].Name != "subfolder" {
		t.Fatalf("unexpected second group: %+v", grouped[1])
	}
}

func TestLocalLinkRoutesAndHandlersCRUD(t *testing.T) {
	_, _, mux := initTestModuleEnv(t)

	// 1. Downloads starts empty
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, newLocalReq(http.MethodGet, "/api/modules/locallink/downloads", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("GET downloads = %d", rec.Code)
	}

	// 2. Handlers GET empty, POST save valid script, DELETE remove
	scriptPath := filepath.Join(t.TempDir(), "editor.sh")
	if err := os.WriteFile(scriptPath, []byte("#!/bin/sh\nexit 0\n"), 0755); err != nil {
		t.Fatal(err)
	}

	payload, _ := json.Marshal(map[string]interface{}{
		"extension":  "dx",
		"executable": scriptPath,
		"args":       []string{"--open", "{file}"},
	})
	rec = httptest.NewRecorder()
	mux.ServeHTTP(rec, newLocalReq(http.MethodPost, "/api/modules/locallink/handlers", bytes.NewReader(payload)))
	if rec.Code != http.StatusOK {
		t.Fatalf("POST handlers = %d: %s", rec.Code, rec.Body.String())
	}

	rec = httptest.NewRecorder()
	mux.ServeHTTP(rec, newLocalReq(http.MethodGet, "/api/modules/locallink/handlers", nil))
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `".dx"`) {
		t.Fatalf("GET handlers unexpected: %d %s", rec.Code, rec.Body.String())
	}

	rec = httptest.NewRecorder()
	mux.ServeHTTP(rec, newLocalReq(http.MethodDelete, "/api/modules/locallink/handlers?ext=.dx", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("DELETE handlers = %d: %s", rec.Code, rec.Body.String())
	}

	rec = httptest.NewRecorder()
	mux.ServeHTTP(rec, newLocalReq(http.MethodGet, "/api/modules/locallink/handlers", nil))
	if strings.Contains(rec.Body.String(), `".dx"`) {
		t.Fatalf("expected .dx removed, got %s", rec.Body.String())
	}

	// 3. Reject traversal in open and open-dir
	for _, endpoint := range []string{"/api/modules/locallink/open?path=/etc/passwd", "/api/modules/locallink/open-dir?path=/etc/passwd"} {
		rec = httptest.NewRecorder()
		mux.ServeHTTP(rec, newLocalReq(http.MethodPost, endpoint, nil))
		if rec.Code != http.StatusBadRequest {
			t.Errorf("%s returned %d, want 400", endpoint, rec.Code)
		}
	}
}

func TestHandleDeepLinkDownloadEditAndUpload(t *testing.T) {
	mod, host, mux := initTestModuleEnv(t)

	var uploadReceived atomic.Bool
	var uploadedContent string
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.Method {
		case http.MethodGet:
			w.Header().Set("Content-Disposition", `attachment; filename="spectrum.dx"`)
			_, _ = w.Write([]byte("initial-spectrum"))
		case http.MethodPost:
			if err := r.ParseMultipartForm(1 << 20); err != nil {
				t.Errorf("ParseMultipartForm: %v", err)
				w.WriteHeader(http.StatusBadRequest)
				return
			}
			f, _, err := r.FormFile("file")
			if err != nil {
				t.Errorf("FormFile: %v", err)
				w.WriteHeader(http.StatusBadRequest)
				return
			}
			defer f.Close()
			b, _ := io.ReadAll(f)
			uploadedContent = string(b)
			uploadReceived.Store(true)
			w.WriteHeader(http.StatusOK)
		}
	}))
	defer ts.Close()

	// Point .dx handler to a safe no-op executable so openFileInOS succeeds headlessly.
	var noopHandler config.FileHandler
	if runtime.GOOS == "windows" {
		comspec := os.Getenv("COMSPEC")
		if strings.TrimSpace(comspec) == "" {
			comspec = "cmd.exe"
		}
		noopHandler = config.FileHandler{Executable: comspec, Args: []string{"/c", "rem"}}
	} else {
		noop := filepath.Join(t.TempDir(), "noop.sh")
		if err := os.WriteFile(noop, []byte("#!/bin/sh\nexit 0\n"), 0755); err != nil {
			t.Fatal(err)
		}
		noopHandler = config.FileHandler{Executable: noop}
	}
	if _, _, err := config.SetFileHandler(".dx", noopHandler); err != nil {
		t.Fatal(err)
	}

	dlURL := ts.URL + "/api/v1/tpas/tok123"
	q := url.Values{"url": {dlURL}, "path": {"sample/A1"}}
	if err := mod.HandleDeepLink(context.Background(), "open", q, "chemotion://locallink/open?"+q.Encode()); err != nil {
		t.Fatalf("HandleDeepLink failed: %v", err)
	}

	if !host.waitForStatus(t, "File downloaded successfully!", 5*time.Second) {
		t.Fatalf("download timed out; status=%q", host.StatusSnapshot().StatusText)
	}

	list, err := db.LoadDownloads()
	if err != nil || len(list) != 1 {
		t.Fatalf("expected 1 tracked download, err=%v len=%d", err, len(list))
	}

	// Verify /downloads redacts Token & SourceUrl.
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, newLocalReq(http.MethodGet, "/api/modules/locallink/downloads", nil))
	if strings.Contains(rec.Body.String(), "tok123") {
		t.Fatalf("/downloads response leaked upload token: %s", rec.Body.String())
	}

	// Modify file on disk, duplicate it, scan, and batch upload-all & delete.
	if err := os.WriteFile(list[0].FilePath, []byte("edited-spectrum"), 0644); err != nil {
		t.Fatal(err)
	}

	rec = httptest.NewRecorder()
	mux.ServeHTTP(rec, newLocalReq(http.MethodPost, "/api/modules/locallink/upload-all?role=delete", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("POST upload-all = %d: %s", rec.Code, rec.Body.String())
	}
	if !host.waitForStatus(t, "uploaded successfully", 5*time.Second) {
		t.Fatalf("upload timed out; status=%q", host.StatusSnapshot().StatusText)
	}
	if !uploadReceived.Load() || uploadedContent != "edited-spectrum" {
		t.Fatalf("unexpected upload state: received=%v content=%q", uploadReceived.Load(), uploadedContent)
	}
	after, _ := db.LoadDownloads()
	if len(after) != 0 {
		t.Fatalf("expected downloaded record deleted after role=delete upload, got %d", len(after))
	}
}

func TestBuildUploadURLAndOpenCommand(t *testing.T) {
	got, err := buildUploadURL("https://eln.example.org/api/v1/tpas/old", "new+tok/1")
	if err != nil || got != "https://eln.example.org/api/v1/tpas/new+tok%2F1" {
		t.Fatalf("buildUploadURL unexpected: got=%q err=%v", got, err)
	}

	bin, args := buildOpenFileCommand("darwin", "/tmp/a.mol", config.FileHandler{
		Executable: "/Applications/ChemDraw.app",
		Args:       []string{"--mode", "2d", "{file}"},
	}, true)
	if bin != "open" || len(args) != 6 || args[1] != "/Applications/ChemDraw.app" || args[2] != "--args" || args[5] != "/tmp/a.mol" {
		t.Fatalf("unexpected darwin .app command: bin=%q args=%#v", bin, args)
	}
}

func TestDuplicateScanClearAndConcurrency(t *testing.T) {
	mod, host, mux := initTestModuleEnv(t)

	root := config.GetDownloadDirectory()
	sampleFile := filepath.Join(root, "eln_org", "raw.txt")
	if err := os.MkdirAll(filepath.Dir(sampleFile), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(sampleFile, []byte("hello"), 0644); err != nil {
		t.Fatal(err)
	}
	sum, _ := monitor.CalculateSHA256(sampleFile)

	item := db.DownloadModel{
		FileId:                db.NewFileID(),
		FileName:              "raw.txt",
		OriginalFileName:      "raw.txt",
		FilePath:              sampleFile,
		FileSumOnDownload:     sum,
		FileSize:              "5.00 B",
		FileDownloadTimeStamp: time.Now(),
		Origin:                "eln.org",
	}
	if err := db.AppendDownload(item); err != nil {
		t.Fatal(err)
	}

	// Duplicate
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, newLocalReq(http.MethodPost, "/api/modules/locallink/duplicate?fileId="+strings.TrimSpace(jsonNumberString(item.FileId)), nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("duplicate failed: %d %s", rec.Code, rec.Body.String())
	}

	// Untracked sibling discovered on /scan
	sibling := filepath.Join(filepath.Dir(sampleFile), "extra.txt")
	if err := os.WriteFile(sibling, []byte("extra"), 0644); err != nil {
		t.Fatal(err)
	}
	rec = httptest.NewRecorder()
	mux.ServeHTTP(rec, newLocalReq(http.MethodPost, "/api/modules/locallink/scan", nil))
	if rec.Code != http.StatusOK || !strings.Contains(host.StatusSnapshot().StatusText, "1 new files added") {
		t.Fatalf("scan unexpected: code=%d status=%q", rec.Code, host.StatusSnapshot().StatusText)
	}

	// Locked transfer rejects concurrent upload / delete / clear-all with 409 Conflict
	mod.transferMu.Lock()
	for _, ep := range []string{
		"/api/modules/locallink/upload",
		"/api/modules/locallink/clear-all",
		"/api/modules/locallink/delete?fileId=1",
	} {
		rec = httptest.NewRecorder()
		mux.ServeHTTP(rec, newLocalReq(http.MethodPost, ep, nil))
		if rec.Code != http.StatusConflict {
			t.Errorf("%s while transfer locked returned %d, want 409", ep, rec.Code)
		}
	}
	mod.transferMu.Unlock()

	// Clear-all cleans DB and disk
	rec = httptest.NewRecorder()
	mux.ServeHTTP(rec, newLocalReq(http.MethodPost, "/api/modules/locallink/clear-all", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("clear-all failed: %d %s", rec.Code, rec.Body.String())
	}
	if list, _ := db.LoadDownloads(); len(list) != 0 {
		t.Fatalf("expected 0 items after clear-all, got %d", len(list))
	}
}

func jsonNumberString(id float64) string {
	b, _ := json.Marshal(int64(id))
	return string(b)
}
