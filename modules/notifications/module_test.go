package notifications

import (
	"bytes"
	"context"
	"encoding/json"
	"encoding/pem"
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

	"github.com/Chemotion/ChemDesktop/core"
	"github.com/Chemotion/ChemDesktop/core/client"
	"github.com/Chemotion/ChemDesktop/core/config"
)

type notifCall struct {
	title string
	body  string
}

type stubHost struct {
	mu         sync.Mutex
	appDir     string
	tokens     config.TokenStore
	notifs     []notifCall
	attention  map[string]string
	openedURLs []string
	revision   int64
}

func newStubHost(t *testing.T) *stubHost {
	t.Helper()
	return &stubHost{
		appDir:   config.GetAppDataDir(),
		tokens:   config.NewFileTokenStore(""),
		revision: 1,
	}
}

func (s *stubHost) AppVersion() string             { return "0.1.0" }
func (s *stubHost) BaseURL() string                { return "http://127.0.0.1:" + core.DefaultPort }
func (s *stubHost) AppDataDir() string             { return s.appDir }
func (s *stubHost) ModuleDataDir(id string) string { p, _ := config.GetModuleDataDir(id); return p }
func (s *stubHost) Tokens() config.TokenStore      { return s.tokens }
func (s *stubHost) HTTPClient() *http.Client       { return client.HTTPClient() }
func (s *stubHost) ClientInfo() string             { return "ChemDesktop/0.1.0" }
func (s *stubHost) RedactError(err error, secrets ...string) error {
	return client.RedactError(err, secrets...)
}
func (s *stubHost) Notify(title, message string) {
	s.mu.Lock()
	s.notifs = append(s.notifs, notifCall{title: title, body: message})
	s.mu.Unlock()
}
func (s *stubHost) SetStatus(string, float64, string, bool) {}
func (s *stubHost) MarkUpdated() {
	s.mu.Lock()
	s.revision++
	s.mu.Unlock()
}
func (s *stubHost) StatusSnapshot() core.StatusSnapshot {
	return core.StatusSnapshot{AppVersion: "0.1.0"}
}
func (s *stubHost) SetAttention(key, text string) {
	s.mu.Lock()
	if s.attention == nil {
		s.attention = make(map[string]string)
	}
	if text == "" {
		delete(s.attention, key)
	} else {
		s.attention[key] = text
	}
	s.mu.Unlock()
}
func (s *stubHost) OpenBrowserURL(rawURL string) error {
	if _, err := core.ValidateBrowserURL(rawURL); err != nil {
		return err
	}
	s.mu.Lock()
	s.openedURLs = append(s.openedURLs, rawURL)
	s.mu.Unlock()
	return nil
}
func (s *stubHost) OpenModuleTab(moduleID string) error {
	return s.OpenBrowserURL(s.BaseURL() + "/#" + moduleID)
}

func (s *stubHost) clearNotifs() {
	s.mu.Lock()
	s.notifs = nil
	s.mu.Unlock()
}

func (s *stubHost) getNotifs() []notifCall {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]notifCall, len(s.notifs))
	copy(out, s.notifs)
	return out
}

func (s *stubHost) attentionFor(key string) string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.attention[key]
}

func initNotifEnv(t *testing.T) (*Module, *stubHost, *http.ServeMux) {
	t.Helper()
	dir := t.TempDir()
	if runtime.GOOS == "windows" {
		t.Setenv("APPDATA", dir)
		t.Setenv("USERPROFILE", dir)
	} else {
		t.Setenv("XDG_CONFIG_HOME", dir)
		t.Setenv("HOME", dir)
	}
	host := newStubHost(t)
	mod := New(host)
	mux := http.NewServeMux()
	mod.RegisterRoutes(mux, func(fn http.HandlerFunc) http.HandlerFunc { return fn })
	return mod, host, mux
}

func trustTLSServer(t *testing.T, ts *httptest.Server) {
	t.Helper()
	cert := ts.Certificate()
	pemBytes := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: cert.Raw})
	caFile := filepath.Join(t.TempDir(), "eln-ca.pem")
	if err := os.WriteFile(caFile, pemBytes, 0600); err != nil {
		t.Fatal(err)
	}
	if warnings := client.ConfigureTLS(caFile); len(warnings) > 0 {
		t.Fatalf("ConfigureTLS warnings: %v", warnings)
	}
	t.Cleanup(func() {
		client.ConfigureTLS("")
	})
}

func doJSONReq(t *testing.T, mux *http.ServeMux, method, path string, body interface{}) *httptest.ResponseRecorder {
	t.Helper()
	var buf bytes.Buffer
	if body != nil {
		if err := json.NewEncoder(&buf).Encode(body); err != nil {
			t.Fatal(err)
		}
	}
	req := httptest.NewRequest(method, path, &buf)
	req.Host = "127.0.0.1:" + core.DefaultPort
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	return rec
}

func TestPairingPollETagCoalesceAuthPauseAndAck(t *testing.T) {
	mod, host, mux := initNotifEnv(t)

	var mode atomic.Value
	mode.Store("two")
	var lastAfter atomic.Value
	var lastIfNoneMatch atomic.Value
	var hitCount atomic.Int32

	ts := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hitCount.Add(1)
		if r.URL.Path != "/services/api/notifications" {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		if r.Header.Get("Authorization") != "Bearer chemtoken_pair123" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		lastAfter.Store(r.URL.Query().Get("after"))
		lastIfNoneMatch.Store(r.Header.Get("If-None-Match"))

		switch mode.Load().(string) {
		case "two":
			w.Header().Set("ETag", `"etag-2"`)
			_ = json.NewEncoder(w).Encode(map[string]interface{}{
				"nextCursor": "cur-2",
				"items": []map[string]interface{}{
					{"id": "n1", "title": "Reaction complete", "body": "Yield 92%", "url": "/samples/1", "createdAt": "2026-11-30T10:00:01Z"},
					{"id": 2, "title": "Review requested", "body": "Check NMR", "url": "/reactions/2", "createdAt": "2026-11-30T10:00:02Z"},
				},
			})
		case "304":
			w.Header().Set("ETag", `"etag-2"`)
			w.WriteHeader(http.StatusNotModified)
		case "five":
			w.Header().Set("ETag", `"etag-7"`)
			_ = json.NewEncoder(w).Encode([]map[string]interface{}{
				{"id": "n3", "title": "Batch 1", "body": "Done", "createdAt": "2026-11-30T11:00:01Z"},
				{"id": "n4", "title": "Batch 2", "body": "Done", "createdAt": "2026-11-30T11:00:02Z"},
				{"id": "n5", "title": "Batch 3", "body": "Done", "createdAt": "2026-11-30T11:00:03Z"},
				{"id": "n6", "title": "Batch 4", "body": "Done", "createdAt": "2026-11-30T11:00:04Z"},
				{"id": "n7", "title": "Latest Sample", "body": "All green", "createdAt": "2026-11-30T11:00:05Z"},
			})
		case "401":
			w.WriteHeader(http.StatusUnauthorized)
		case "500":
			w.WriteHeader(http.StatusInternalServerError)
		}
	}))
	defer ts.Close()
	trustTLSServer(t, ts)

	// 1. Pair via chemotion://notifications/pair deep link (bypass async background poll for deterministic testing).
	q := url.Values{
		"origin": {ts.URL},
		"name":   {"Campus ELN"},
		"token":  {"chemtoken_pair123"},
	}
	if err := mod.HandleDeepLink(context.Background(), "pair", q, "chemotion://notifications/pair?"+q.Encode()); err != nil {
		t.Fatalf("HandleDeepLink pair failed: %v", err)
	}
	// Poll explicitly now so test assertions are synchronous.
	nc := config.LoadNotificationConfig()
	if len(nc.Profiles) != 1 {
		t.Fatalf("expected 1 paired profile, got %d", len(nc.Profiles))
	}
	profID := nc.Profiles[0].ID

	// Verify secret file exists with 0600 permissions and /state NEVER leaks chemtoken.
	secPath := filepath.Join(host.AppDataDir(), "secrets.json")
	info, err := os.Stat(secPath)
	if err != nil {
		t.Fatalf("expected secrets.json: %v", err)
	}
	if runtime.GOOS != "windows" && info.Mode().Perm() != 0600 {
		t.Fatalf("expected 0600 on secrets.json, got %v", info.Mode().Perm())
	}

	// Wait deterministically for the async post-pair poll goroutine to finish.
	mod.wg.Wait()
	host.clearNotifs()

	// Ensure deterministic test start by checking state & polling 304 vs fresh.
	rec := doJSONReq(t, mux, http.MethodGet, "/api/modules/notifications/state", nil)
	if rec.Code != http.StatusOK || strings.Contains(rec.Body.String(), "chemtoken_pair123") {
		t.Fatalf("/state invalid or leaked token: code=%d body=%s", rec.Code, rec.Body.String())
	}

	// 2. Expect 304 Not Modified on next PollAll with If-None-Match & cursor sent.
	mode.Store("304")
	mod.PollAll(context.Background(), false)
	if got := lastIfNoneMatch.Load().(string); got != `"etag-2"` {
		t.Fatalf("expected If-None-Match=\"etag-2\", got %q", got)
	}
	if got := lastAfter.Load().(string); got != "cur-2" {
		t.Fatalf("expected after=cur-2, got %q", got)
	}
	if n := host.getNotifs(); len(n) != 0 {
		t.Fatalf("expected 0 notifications on 304, got %+v", n)
	}

	// 3. 5 items at once -> coalesced into ONE desktop notification.
	mode.Store("five")
	mod.PollAll(context.Background(), false)
	n := host.getNotifs()
	if len(n) != 1 || !strings.Contains(n[0].title, "5 new notifications from Campus ELN") {
		t.Fatalf("expected 1 coalesced notification, got %+v", n)
	}

	// Verify total stored items = 7 (2 initial + 5 batch).
	rec = doJSONReq(t, mux, http.MethodGet, "/api/modules/notifications/state", nil)
	var stateResp struct {
		UnreadCount int                `json:"unreadCount"`
		Items       []NotificationItem `json:"items"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &stateResp); err != nil {
		t.Fatal(err)
	}
	if stateResp.UnreadCount != 7 || len(stateResp.Items) != 7 {
		t.Fatalf("expected 7 unread items, got unread=%d total=%d", stateResp.UnreadCount, len(stateResp.Items))
	}

	// 4. Ack single item, open relative item URL safely, and Ack all.
	rec = doJSONReq(t, mux, http.MethodPost, "/api/modules/notifications/open", map[string]string{
		"profileId": profID,
		"id":        "n1",
	})
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "/samples/1") {
		t.Fatalf("open notification failed: code=%d body=%s", rec.Code, rec.Body.String())
	}

	rec = doJSONReq(t, mux, http.MethodPost, "/api/modules/notifications/ack", map[string]interface{}{"all": true})
	if rec.Code != http.StatusOK {
		t.Fatalf("ack all failed: %d", rec.Code)
	}

	// 5. 500 Internal Server Error -> offline + backoff.
	mode.Store("500")
	mod.PollAll(context.Background(), false)
	if prof := config.LoadNotificationConfig().Profiles[0]; prof.Status != "offline" {
		t.Fatalf("expected offline status on 500, got %q", prof.Status)
	}
	hitsBeforeBackoff := hitCount.Load()
	mod.PollAll(context.Background(), false)
	if hitCount.Load() != hitsBeforeBackoff {
		t.Fatalf("expected backoff to skip non-forced poll, hits=%d -> %d", hitsBeforeBackoff, hitCount.Load())
	}

	// Forced poll hits server again; 401 pauses polling cleanly & reveals tray reconnect.
	host.clearNotifs()
	mode.Store("401")
	mod.PollProfileNow(context.Background(), profID)
	if prof := config.LoadNotificationConfig().Profiles[0]; prof.Status != "expired" {
		t.Fatalf("expected expired status on 401, got %q", prof.Status)
	}
	if title, visible, _ := mod.tray.reconnectOne.State(); !visible || !strings.Contains(title, "Campus ELN") {
		t.Fatalf("expected reconnect tray item revealed, got visible=%v title=%q", visible, title)
	}
	if got := host.attentionFor(attentionReconnect); !strings.Contains(got, "Campus ELN") {
		t.Fatalf("expected reconnect attention, got %q", got)
	}
	hitsOn401 := hitCount.Load()
	mod.PollAll(context.Background(), false)
	if hitCount.Load() != hitsOn401 {
		t.Fatalf("expected expired profile paused on PollAll(false), hits %d -> %d", hitsOn401, hitCount.Load())
	}

	// 6. Unpair removes profile, token, and history and hides tray slot.
	rec = doJSONReq(t, mux, http.MethodPost, "/api/modules/notifications/unpair", map[string]string{"profileId": profID})
	if rec.Code != http.StatusOK {
		t.Fatalf("unpair failed: %d", rec.Code)
	}
	if len(config.LoadNotificationConfig().Profiles) != 0 {
		t.Fatal("expected 0 profiles after unpair")
	}
	if host.Tokens().Has(tokenKey(profID)) {
		t.Fatal("expected token removed after unpair")
	}
	if _, visible, _ := mod.tray.reconnectOne.State(); visible {
		t.Fatal("expected reconnect tray hidden after unpair")
	}
	if got := host.attentionFor(attentionReconnect); got != "" {
		t.Fatalf("expected reconnect attention cleared after unpair, got %q", got)
	}
}

func TestNormalizeOriginAndUnsafeURLGuards(t *testing.T) {
	if _, _, err := NormalizeOrigin("http://eln.example.org"); err == nil {
		t.Error("expected http:// non-localhost origin rejected")
	}
	orig, _, err := NormalizeOrigin("https://ELN.Example.org:8443/some/path/")
	if err != nil || orig != "https://eln.example.org:8443" {
		t.Fatalf("unexpected canonical origin: orig=%q err=%v", orig, err)
	}
	localOrig, _, err := NormalizeOrigin("http://localhost:3000/")
	if err != nil || localOrig != "http://localhost:3000" {
		t.Fatalf("expected localhost allowed: %q err=%v", localOrig, err)
	}

	_, host, mux := initNotifEnv(t)
	mod := New(host)
	_, _ = mod.store.Merge("p1", "ELN", "https://eln.example.org", []IncomingItem{
		{ID: "bad-js", Title: "XSS", URL: "javascript:alert(1)", CreatedAt: "2026-11-30T10:00:00Z"},
		{ID: "bad-cross", Title: "Phish", URL: "https://evil.example/phish", CreatedAt: "2026-11-30T10:01:00Z"},
		{ID: "bad-proto", Title: "ProtoRel", URL: "//evil.example/phish", CreatedAt: "2026-11-30T10:02:00Z"},
		{ID: "ok-same", Title: "Valid Same Origin", URL: "https://ELN.example.org/samples/9", CreatedAt: "2026-11-30T11:30:00+02:00"},
	})

	for _, id := range []string{"bad-js", "bad-cross", "bad-proto"} {
		rec := doJSONReq(t, mux, http.MethodPost, "/api/modules/notifications/open", map[string]string{"id": id})
		if rec.Code != http.StatusBadRequest {
			t.Fatalf("expected 400 for unsafe URL %q, got %d (%v)", id, rec.Code, io.Discard)
		}
	}

	rec := doJSONReq(t, mux, http.MethodPost, "/api/modules/notifications/open", map[string]string{"id": "ok-same"})
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "/samples/9") {
		t.Fatalf("expected 200 for same-origin URL, got %d body=%s", rec.Code, rec.Body.String())
	}

	// Verify mixed timezone timestamp ordering (11:30+02:00 == 09:30Z, so 10:02Z sorts newest first).
	items, err := mod.store.List()
	if err != nil || len(items) != 4 {
		t.Fatalf("expected 4 items, err=%v len=%d", err, len(items))
	}
	if items[0].ID != "bad-proto" || items[len(items)-1].ID != "ok-same" {
		t.Fatalf("unexpected mixed-timezone sort order: first=%q last=%q", items[0].ID, items[len(items)-1].ID)
	}

	// Verify multi-ELN expired tray wording and dashboard target.
	_, _ = config.UpsertNotificationProfile(config.NotificationProfile{ID: "e1", Name: "ELN A", Origin: "https://a.example.org", Status: "expired"})
	_, _ = config.UpsertNotificationProfile(config.NotificationProfile{ID: "e2", Name: "ELN B", Origin: "https://b.example.org", Status: "expired"})
	mod.refreshReconnectTray()
	if _, visible, _ := mod.tray.reconnectOne.State(); visible {
		t.Fatal("single reconnect entry should hide when 2 ELNs expired")
	}
	if title, visible, _ := mod.tray.reconnectMenu.State(); !visible || title != "Reconnect 2 ELNs" {
		t.Fatalf("expected multi-ELN reconnect submenu, got visible=%v title=%q", visible, title)
	}
	for i, want := range []string{"ELN A", "ELN B"} {
		if title, visible, _ := mod.tray.slots[i].State(); !visible || title != want {
			t.Fatalf("slot %d = %q visible=%v; want %q", i, title, visible, want)
		}
	}
	if _, visible, _ := mod.tray.slots[2].State(); visible {
		t.Fatal("slot 2 should be hidden with 2 expired ELNs")
	}
	mod.openReconnectSlot(1)
	if last := host.openedURLs[len(host.openedURLs)-1]; !strings.HasPrefix(last, "https://b.example.org/") {
		t.Fatalf("slot 1 should open ELN B's pairing page, opened %q", last)
	}
}
