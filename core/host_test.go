package core

import (
	"bytes"
	"context"
	"encoding/json"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/spf13/cobra"
)

type stubModule struct {
	meta        ModuleMeta
	lastAction  string
	lastQuery   url.Values
	lastRawURL  string
	returnError error
	commands    []*cobra.Command
	uiFS        fs.FS
}

func (s *stubModule) Meta() ModuleMeta { return s.meta }
func (s *stubModule) RegisterRoutes(mux *http.ServeMux, wrap func(http.HandlerFunc) http.HandlerFunc) {
	mux.HandleFunc("/api/modules/"+s.meta.ID+"/ping", wrap(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("ok:" + s.meta.ID + ":" + r.Method))
	}))
	mux.HandleFunc("/api/modules/"+s.meta.ID+"/events", wrap(func(w http.ResponseWriter, r *http.Request) {
		flusher, ok := w.(http.Flusher)
		if !ok {
			http.Error(w, "flusher unsupported", http.StatusInternalServerError)
			return
		}
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = w.Write([]byte("data: hello\n\n"))
		flusher.Flush()
	}))
}
func (s *stubModule) HandleDeepLink(_ context.Context, action string, query url.Values, rawURL string) error {
	s.lastAction = action
	s.lastQuery = query
	s.lastRawURL = rawURL
	return s.returnError
}
func (s *stubModule) TrayActions() []TrayAction      { return nil }
func (s *stubModule) Start(context.Context) error    { return nil }
func (s *stubModule) Shutdown(context.Context) error { return nil }
func (s *stubModule) Commands() []*cobra.Command     { return s.commands }
func (s *stubModule) FrontendFS() (fs.FS, error)     { return s.uiFS, nil }

func setupTestHostEnv(t *testing.T) {
	t.Helper()
	dir := t.TempDir()
	if runtime.GOOS == "windows" {
		t.Setenv("APPDATA", dir)
		t.Setenv("USERPROFILE", dir)
	} else {
		t.Setenv("XDG_CONFIG_HOME", dir)
		t.Setenv("HOME", dir)
	}
}

func TestRouteDeepLinkVariants(t *testing.T) {
	cases := []struct {
		raw        string
		wantMod    string
		wantAction string
		wantErr    bool
	}{
		{"chemotion://?url=https%3A%2F%2Feln.org%2Fdl&path=p", "locallink", "open", false},
		{"chemotion://open?url=https%3A%2F%2Feln.org%2Fdl", "locallink", "open", false},
		{"chemotion://locallink/open?url=https%3A%2F%2Feln.org%2Fdl", "locallink", "open", false},
		{"chemotion://notifications/pair?origin=https%3A%2F%2Feln.org&token=chemtoken_abc", "notifications", "pair", false},
		{"https://example.com/foo", "", "", true},
	}

	for _, tc := range cases {
		mod, act, _, err := RouteDeepLink(tc.raw)
		if tc.wantErr {
			if err == nil {
				t.Errorf("RouteDeepLink(%q) expected error, got %q/%q", tc.raw, mod, act)
			}
			continue
		}
		if err != nil || mod != tc.wantMod || act != tc.wantAction {
			t.Errorf("RouteDeepLink(%q) = (%q, %q, err=%v), want (%q, %q)", tc.raw, mod, act, err, tc.wantMod, tc.wantAction)
		}
	}
}

func TestValidateBrowserURL(t *testing.T) {
	if u, err := ValidateBrowserURL("https://eln.example.org/samples/1"); err != nil || u == "" {
		t.Fatalf("expected valid https URL, got %q err=%v", u, err)
	}
	for _, bad := range []string{"javascript:alert(1)", "file:///etc/passwd", "https:///missing-host", ""} {
		if _, err := ValidateBrowserURL(bad); err == nil {
			t.Errorf("expected ValidateBrowserURL(%q) to fail", bad)
		}
	}
}

func TestHostCoreRoutesAndDeepLinkDispatch(t *testing.T) {
	setupTestHostEnv(t)

	h := NewHost(HostConfig{Version: "0.1.0", Port: DefaultPort})
	localMod := &stubModule{meta: ModuleMeta{ID: "locallink", Name: "Local Files"}}
	notifMod := &stubModule{meta: ModuleMeta{ID: "notifications", Name: "Notifications"}}
	assistMod := &stubModule{
		meta: ModuleMeta{ID: "assistant", Name: "Assistant", ScriptURL: "/modules/assistant/index.js"},
		uiFS: fstest.MapFS{
			"index.js": &fstest.MapFile{Data: []byte("console.log('assistant');\n")},
		},
	}
	if err := h.RegisterModule(localMod); err != nil {
		t.Fatal(err)
	}
	if err := h.RegisterModule(notifMod); err != nil {
		t.Fatal(err)
	}
	if err := h.RegisterModule(assistMod); err != nil {
		t.Fatal(err)
	}

	modDir := h.ModuleDataDir("assistant")
	if filepath.Base(modDir) != "assistant" {
		t.Fatalf("unexpected ModuleDataDir: %q", modDir)
	}
	if _, err := os.Stat(modDir); err != nil {
		t.Fatalf("expected ModuleDataDir created: %v", err)
	}

	sa, err := NewSessionAuth("")
	if err != nil {
		t.Fatal(err)
	}
	defer sa.Cleanup()
	h.auth = sa

	mux, err := h.BuildMux(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	handler := WithCSRFGuard(DefaultPort, sa.Middleware(mux))

	doReq := func(method, target string, body interface{}) *httptest.ResponseRecorder {
		var rdr bytes.Buffer
		if body != nil {
			_ = json.NewEncoder(&rdr).Encode(body)
		}
		req := httptest.NewRequest(method, target, &rdr)
		req.Host = "127.0.0.1:" + DefaultPort
		req.Header.Set("Authorization", "Bearer "+sa.PairingToken())
		req.Header.Set("Content-Type", "application/json")
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		return rec
	}

	// Status reports ChemDesktop + registered modules.
	rec := doReq(http.MethodGet, "/api/core/status", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /api/core/status = %d: %s", rec.Code, rec.Body.String())
	}
	var st map[string]interface{}
	if err := json.Unmarshal(rec.Body.Bytes(), &st); err != nil {
		t.Fatal(err)
	}
	if st["appName"] != "ChemDesktop" {
		t.Fatalf("expected appName ChemDesktop, got %v", st["appName"])
	}

	// Theme toggle persists.
	if rec := doReq(http.MethodPost, "/api/core/theme", map[string]bool{"isDark": true}); rec.Code != http.StatusOK {
		t.Fatalf("POST /api/core/theme = %d", rec.Code)
	}

	// Deep link via HTTP API dispatches to notifications module.
	dl := "chemotion://notifications/pair?origin=https%3A%2F%2Feln.example.org&token=chemtoken_secret"
	if rec := doReq(http.MethodPost, "/api/core/deeplink", map[string]string{"url": dl}); rec.Code != http.StatusOK {
		t.Fatalf("POST /api/core/deeplink = %d: %s", rec.Code, rec.Body.String())
	}
	if notifMod.lastAction != "pair" || notifMod.lastQuery.Get("origin") != "https://eln.example.org" {
		t.Fatalf("unexpected notifications dispatch: action=%q query=%v", notifMod.lastAction, notifMod.lastQuery)
	}

	// Bare deep link dispatches to locallink module.
	dlBare := "chemotion://?url=https%3A%2F%2Feln.example.org%2Fdl%2Ftok&path=sample"
	if rec := doReq(http.MethodPost, "/api/core/deeplink", map[string]string{"url": dlBare}); rec.Code != http.StatusOK {
		t.Fatalf("POST /api/core/deeplink bare = %d: %s", rec.Code, rec.Body.String())
	}
	if localMod.lastAction != "open" || localMod.lastQuery.Get("path") != "sample" {
		t.Fatalf("unexpected locallink dispatch: action=%q query=%v", localMod.lastAction, localMod.lastQuery)
	}

	// Unknown module deep link returns 400 and error must not leak secrets.
	rec = doReq(http.MethodPost, "/api/core/deeplink", map[string]string{"url": "chemotion://unknown/act"})
	if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), "unknown module") {
		t.Fatalf("expected 400 for unknown module, got %d %q", rec.Code, rec.Body.String())
	}

	// Mutating /api/* request without X-Requested-With or Bearer token is rejected by CSRF guard.
	for _, method := range []string{http.MethodPost, http.MethodPut, http.MethodPatch} {
		badReq := httptest.NewRequest(method, "/api/modules/assistant/ping", strings.NewReader(`{}`))
		badReq.Host = "127.0.0.1:" + DefaultPort
		badRec := httptest.NewRecorder()
		handler.ServeHTTP(badRec, badReq)
		if badRec.Code != http.StatusForbidden {
			t.Fatalf("expected 403 when missing CSRF header on %s, got %d", method, badRec.Code)
		}

		goodRec := doReq(method, "/api/modules/assistant/ping", map[string]string{"ok": "1"})
		if goodRec.Code != http.StatusOK || goodRec.Body.String() != "ok:assistant:"+method {
			t.Fatalf("%s /api/modules/assistant/ping = %d body=%q", method, goodRec.Code, goodRec.Body.String())
		}
	}

	// SSE endpoint retains http.Flusher through WithCSRFGuard + SessionAuth + BuildMux wrap.
	sseRec := doReq(http.MethodGet, "/api/modules/assistant/events", nil)
	if sseRec.Code != http.StatusOK || !sseRec.Flushed || !strings.Contains(sseRec.Body.String(), "data: hello") {
		t.Fatalf("SSE check failed: code=%d flushed=%v body=%q", sseRec.Code, sseRec.Flushed, sseRec.Body.String())
	}

	// UIModule static asset mount serves /modules/<id>/index.js.
	uiReq := httptest.NewRequest(http.MethodGet, "/modules/assistant/index.js", nil)
	uiReq.Host = "127.0.0.1:" + DefaultPort
	uiRec := httptest.NewRecorder()
	handler.ServeHTTP(uiRec, uiReq)
	if uiRec.Code != http.StatusOK || !strings.Contains(uiRec.Body.String(), "console.log('assistant')") {
		t.Fatalf("UIModule asset fetch failed: code=%d body=%q", uiRec.Code, uiRec.Body.String())
	}
}

func TestCobraCLIRootAndModuleSubcommands(t *testing.T) {
	setupTestHostEnv(t)

	var subCalled bool
	var gotArgs []string
	subMod := &stubModule{
		meta: ModuleMeta{ID: "assistant", Name: "Assistant"},
		commands: []*cobra.Command{
			{
				Use: "mcp-bridge [session]",
				RunE: func(_ *cobra.Command, args []string) error {
					subCalled = true
					gotArgs = append([]string(nil), args...)
					return nil
				},
			},
		},
	}

	buildRoot := func() *cobra.Command {
		root, err := NewRootCommand(HostConfig{Version: "0.1.0", Port: DefaultPort}, func(h *Host) error {
			return h.RegisterModule(subMod)
		})
		if err != nil {
			t.Fatalf("NewRootCommand: %v", err)
		}
		return root
	}

	// --version prints clean plain string.
	var out bytes.Buffer
	verCmd := buildRoot()
	verCmd.SetOut(&out)
	verCmd.SetArgs([]string{"--version"})
	if err := verCmd.Execute(); err != nil {
		t.Fatalf("--version failed: %v", err)
	}
	if strings.TrimSpace(out.String()) != "ChemDesktop 0.1.0" {
		t.Fatalf("unexpected --version output: %q", out.String())
	}

	// Module subcommand runs headlessly without starting HTTP server.
	subCmd := buildRoot()
	subCmd.SetOut(&bytes.Buffer{})
	subCmd.SetArgs([]string{"mcp-bridge", "sess-42"})
	if err := subCmd.Execute(); err != nil {
		t.Fatalf("mcp-bridge failed: %v", err)
	}
	if !subCalled || len(gotArgs) != 1 || gotArgs[0] != "sess-42" {
		t.Fatalf("expected subcommand invoked with [sess-42], called=%v args=%v", subCalled, gotArgs)
	}

	// update disable works cleanly via Cobra.
	out.Reset()
	updCmd := buildRoot()
	updCmd.SetOut(&out)
	updCmd.SetArgs([]string{"update", "disable"})
	if err := updCmd.Execute(); err != nil {
		t.Fatalf("update disable failed: %v", err)
	}
	if !strings.Contains(out.String(), "Auto-update checks disabled") {
		t.Fatalf("unexpected update disable output: %q", out.String())
	}

	// register and unregister subcommands are wired on the Cobra root.
	rootCmd := buildRoot()
	for _, name := range []string{"register", "unregister"} {
		found, _, err := rootCmd.Find([]string{name})
		if err != nil || found == nil || found.Name() != name {
			t.Fatalf("expected subcommand %q registered on root CLI, found=%v err=%v", name, found, err)
		}
	}
}

// Double-clicking chemdesktop.exe (parent explorer.exe) must start the app, not
// trip Cobra's "This is a command line tool" mousetrap and exit silently.
func TestRootCommandDisablesCobraMousetrap(t *testing.T) {
	prev := cobra.MousetrapHelpText
	t.Cleanup(func() { cobra.MousetrapHelpText = prev })
	cobra.MousetrapHelpText = "This is a command line tool."

	if _, err := NewRootCommand(HostConfig{Version: "0.1.0", Port: DefaultPort}, func(*Host) error { return nil }); err != nil {
		t.Fatalf("NewRootCommand: %v", err)
	}
	if cobra.MousetrapHelpText != "" {
		t.Fatalf("MousetrapHelpText = %q; a launch from Explorer would exit after 5 s", cobra.MousetrapHelpText)
	}
}
