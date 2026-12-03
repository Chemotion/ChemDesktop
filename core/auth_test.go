package core

import (
	"bytes"
	"encoding/json"
	"log"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

func setupTestAuthMux(t *testing.T) (*SessionAuth, http.Handler, string) {
	t.Helper()
	tokenPath := filepath.Join(t.TempDir(), sessionTokenFileName)
	sa, err := NewSessionAuth(tokenPath)
	if err != nil {
		t.Fatalf("NewSessionAuth failed: %v", err)
	}

	mux := http.NewServeMux()
	sa.RegisterRoutes(mux)
	mux.HandleFunc("/api/ping", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("pong"))
	})
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("index"))
	})

	return sa, WithCSRFGuard(DefaultPort, sa.Middleware(mux)), tokenPath
}

func TestSessionAuthTokenFilePermissionsAndRead(t *testing.T) {
	sa, _, tokenPath := setupTestAuthMux(t)

	info, err := os.Stat(tokenPath)
	if err != nil {
		t.Fatalf("stat token file: %v", err)
	}
	if runtime.GOOS != "windows" && info.Mode().Perm() != 0600 {
		t.Fatalf("expected 0600 permissions, got %o", info.Mode().Perm())
	}

	got, err := ReadSessionTokenFile(tokenPath)
	if err != nil {
		t.Fatalf("ReadSessionTokenFile: %v", err)
	}
	if got != sa.PairingToken() {
		t.Fatalf("token mismatch: got %q, want %q", got, sa.PairingToken())
	}

	dashURL := sa.DashboardURL("http://127.0.0.1:" + DefaultPort)
	wantDash := "http://127.0.0.1:" + DefaultPort + "/?token=" + sa.PairingToken()
	if dashURL != wantDash {
		t.Fatalf("DashboardURL = %q, want %q", dashURL, wantDash)
	}

	sa.Cleanup()
	if _, err := os.Stat(tokenPath); !os.IsNotExist(err) {
		t.Fatalf("expected token file removed on Cleanup, stat err=%v", err)
	}
}

func TestSessionAuthMiddlewareAndCookieExchange(t *testing.T) {
	sa, handler, _ := setupTestAuthMux(t)

	req := httptest.NewRequest(http.MethodGet, "/", nil)
	req.Host = "127.0.0.1:" + DefaultPort
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET / status = %d, want 200", rec.Code)
	}

	req = httptest.NewRequest(http.MethodGet, "/api/ping", nil)
	req.Host = "127.0.0.1:" + DefaultPort
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("unauthenticated /api/ping = %d, want 401", rec.Code)
	}

	req = httptest.NewRequest(http.MethodGet, "/api/ping", nil)
	req.Host = "127.0.0.1:" + DefaultPort
	req.Header.Set("Authorization", "Bearer "+sa.PairingToken())
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK || rec.Body.String() != "pong" {
		t.Fatalf("Bearer /api/ping = (%d, %q), want (200, pong)", rec.Code, rec.Body.String())
	}

	body, _ := json.Marshal(map[string]string{"token": sa.PairingToken()})
	req = httptest.NewRequest(http.MethodPost, "/api/core/auth/exchange", bytes.NewReader(body))
	req.Host = "127.0.0.1:" + DefaultPort
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Requested-With", "ChemDesktop")
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("POST /api/core/auth/exchange = %d, want 200: %s", rec.Code, rec.Body.String())
	}

	var sessionCookie *http.Cookie
	for _, c := range rec.Result().Cookies() {
		if c.Name == sessionCookieName {
			sessionCookie = c
			break
		}
	}
	if sessionCookie == nil {
		t.Fatalf("expected %s cookie in response", sessionCookieName)
	}
	if !sessionCookie.HttpOnly || sessionCookie.SameSite != http.SameSiteStrictMode {
		t.Fatalf("expected HttpOnly SameSite=Strict cookie")
	}

	req = httptest.NewRequest(http.MethodGet, "/api/ping", nil)
	req.Host = "127.0.0.1:" + DefaultPort
	req.AddCookie(sessionCookie)
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("cookie /api/ping = %d, want 200", rec.Code)
	}

	req = httptest.NewRequest(http.MethodGet, "/api/ping", nil)
	req.Host = "127.0.0.1:" + DefaultPort
	req.Header.Set("Authorization", "Bearer "+sessionCookie.Value)
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("session cookie used as Bearer should fail with 401, got %d", rec.Code)
	}
}

func TestSessionAuthLockoutAndDecay(t *testing.T) {
	sa, handler, _ := setupTestAuthMux(t)

	current := time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)
	sa.nowFn = func() time.Time { return current }

	for i := 1; i < authFailureThreshold; i++ {
		req := httptest.NewRequest(http.MethodGet, "/api/ping", nil)
		req.Host = "127.0.0.1:" + DefaultPort
		req.RemoteAddr = "127.0.0.1:55555"
		req.Header.Set("Authorization", "Bearer wrong")
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		if rec.Code != http.StatusUnauthorized {
			t.Fatalf("attempt %d: got %d, want 401", i, rec.Code)
		}
	}

	req := httptest.NewRequest(http.MethodGet, "/api/ping", nil)
	req.Host = "127.0.0.1:" + DefaultPort
	req.RemoteAddr = "127.0.0.1:55555"
	req.Header.Set("Authorization", "Bearer wrong")
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusTooManyRequests {
		t.Fatalf("10th attempt: got %d, want 429", rec.Code)
	}
	if strings.TrimSpace(rec.Header().Get("Retry-After")) == "" {
		t.Fatal("expected Retry-After header on 429 response")
	}

	current = current.Add(31 * time.Second)
	req = httptest.NewRequest(http.MethodGet, "/api/ping", nil)
	req.Host = "127.0.0.1:" + DefaultPort
	req.RemoteAddr = "127.0.0.1:55555"
	req.Header.Set("Authorization", "Bearer "+sa.PairingToken())
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("valid token after lockout expiry: got %d, want 200", rec.Code)
	}
}

// lockoutHarness drives SessionAuth through the full handler with a fake clock.
type lockoutHarness struct {
	t       *testing.T
	sa      *SessionAuth
	handler http.Handler
	now     time.Time
}

func newLockoutHarness(t *testing.T) *lockoutHarness {
	sa, handler, _ := setupTestAuthMux(t)
	h := &lockoutHarness{t: t, sa: sa, handler: handler, now: time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)}
	sa.nowFn = func() time.Time { return h.now }
	return h
}

func (h *lockoutHarness) send(req *http.Request) int {
	req.Host = "127.0.0.1:" + DefaultPort
	req.RemoteAddr = "127.0.0.1:55555"
	rec := httptest.NewRecorder()
	h.handler.ServeHTTP(rec, req)
	return rec.Code
}

func (h *lockoutHarness) bearer(token string) int {
	req := httptest.NewRequest(http.MethodGet, "/api/ping", nil)
	req.Header.Set("Authorization", "Bearer "+token)
	return h.send(req)
}

func (h *lockoutHarness) exchange(token string) int {
	body, _ := json.Marshal(map[string]string{"token": token})
	req := httptest.NewRequest(http.MethodPost, "/api/core/auth/exchange", bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Requested-With", "ChemDesktop")
	return h.send(req)
}

func (h *lockoutHarness) lockOut() {
	h.t.Helper()
	for i := 1; i < authFailureThreshold; i++ {
		if code := h.bearer("wrong"); code != http.StatusUnauthorized {
			h.t.Fatalf("failure %d: got %d, want 401", i, code)
		}
	}
	if code := h.bearer("wrong"); code != http.StatusTooManyRequests {
		h.t.Fatalf("failure %d: got %d, want 429", authFailureThreshold, code)
	}
}

// Valid credentials are refused during a lockout too: otherwise 429 vs 200 would
// tell a guesser which guess was right, at any rate.
func TestSessionAuthLockoutAppliesToValidCredentials(t *testing.T) {
	h := newLockoutHarness(t)
	h.lockOut()

	if code := h.bearer(h.sa.PairingToken()); code != http.StatusTooManyRequests {
		t.Fatalf("valid bearer during lockout: got %d, want 429", code)
	}
	if code := h.exchange(h.sa.PairingToken()); code != http.StatusTooManyRequests {
		t.Fatalf("valid exchange during lockout: got %d, want 429", code)
	}

	h.now = h.now.Add(authLockoutBase + time.Second)
	if code := h.exchange(h.sa.PairingToken()); code != http.StatusOK {
		t.Fatalf("valid exchange after the cooldown: got %d, want 200", code)
	}
}

// Pacing guesses (9, pause, 9, ...) no longer dodges the lockout: the budget is
// per minute, however the failures are spread.
func TestSessionAuthLockoutCatchesPacedGuessing(t *testing.T) {
	h := newLockoutHarness(t)
	for i := 1; i <= authFailureThreshold; i++ {
		code := h.bearer("wrong")
		if i < authFailureThreshold && code != http.StatusUnauthorized {
			t.Fatalf("guess %d: got %d, want 401", i, code)
		}
		if i == authFailureThreshold && code != http.StatusTooManyRequests {
			t.Fatalf("guess %d (spread over %v): got %d, want 429", i, time.Duration(i-1)*5*time.Second, code)
		}
		h.now = h.now.Add(5 * time.Second)
	}
}

// A stale tab from a previous run fails at most a few times a minute (the
// frontend stops after its first 401), which never locks the user out.
func TestSessionAuthStaleTabNeverLocksOut(t *testing.T) {
	h := newLockoutHarness(t)
	for i := 0; i < 60; i++ {
		if code := h.bearer("previous-run-token"); code != http.StatusUnauthorized {
			t.Fatalf("stale request %d: got %d, want 401", i, code)
		}
		h.now = h.now.Add(10 * time.Second) // 6 failures a minute
	}
	if code := h.exchange(h.sa.PairingToken()); code != http.StatusOK {
		t.Fatalf("login after an hour of stale polling: got %d, want 200", code)
	}
}

// Authenticated polling must not refill a guesser's budget; a real login does.
func TestSessionAuthOnlyLoginClearsFailures(t *testing.T) {
	h := newLockoutHarness(t)
	for i := 1; i < authFailureThreshold; i++ {
		h.bearer("wrong")
	}
	if code := h.bearer(h.sa.PairingToken()); code != http.StatusOK {
		t.Fatalf("valid poll: got %d, want 200", code)
	}
	if code := h.bearer("wrong"); code != http.StatusTooManyRequests {
		t.Fatalf("guess after a valid poll: got %d, want 429 (poll must not reset the budget)", code)
	}

	h = newLockoutHarness(t)
	for i := 1; i < authFailureThreshold; i++ {
		h.bearer("wrong")
	}
	if code := h.exchange(h.sa.PairingToken()); code != http.StatusOK {
		t.Fatalf("login: got %d, want 200", code)
	}
	if code := h.bearer("wrong"); code != http.StatusUnauthorized {
		t.Fatalf("typo after a login: got %d, want 401 (login clears the budget)", code)
	}
}

// Each further lockout doubles the cooldown; an hour without one forgets that.
func TestSessionAuthLockoutEscalatesAndIsForgotten(t *testing.T) {
	h := newLockoutHarness(t)
	for i, want := range []time.Duration{30 * time.Second, time.Minute, 2 * time.Minute, 4 * time.Minute} {
		h.lockOut()
		h.now = h.now.Add(want - time.Second)
		if code := h.bearer("wrong"); code != http.StatusTooManyRequests {
			t.Fatalf("lockout %d: still locked just before %v? got %d, want 429", i+1, want, code)
		}
		h.now = h.now.Add(2 * time.Second)
	}

	h.now = h.now.Add(authLockoutMemory + time.Minute)
	h.lockOut()
	h.now = h.now.Add(authLockoutBase + time.Second)
	if code := h.exchange(h.sa.PairingToken()); code != http.StatusOK {
		t.Fatalf("after an hour without lockouts the cooldown should be back to %v; got %d", authLockoutBase, code)
	}
}

// The console shows each successful browser login, and nothing for a failed one.
func TestExchangeLogsSuccessfulLogin(t *testing.T) {
	var buf bytes.Buffer
	prevOut, prevFlags := log.Writer(), log.Flags()
	log.SetOutput(&buf)
	log.SetFlags(0)
	t.Cleanup(func() { log.SetOutput(prevOut); log.SetFlags(prevFlags) })

	h := newLockoutHarness(t)
	if code := h.exchange("wrong-wrong-wrong-wrong"); code != http.StatusUnauthorized {
		t.Fatalf("wrong token: got %d, want 401", code)
	}
	if strings.Contains(buf.String(), "Login successful") {
		t.Fatalf("failed login was reported as successful: %q", buf.String())
	}
	if code := h.exchange(h.sa.PairingToken()); code != http.StatusOK {
		t.Fatalf("valid token: got %d, want 200", code)
	}
	if !strings.Contains(buf.String(), "Login successful") {
		t.Fatalf("console output %q lacks the login message", buf.String())
	}
	if strings.Contains(buf.String(), h.sa.PairingToken()) {
		t.Fatal("login message must not contain the access token")
	}
}
