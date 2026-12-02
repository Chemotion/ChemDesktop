package core

import (
	"bytes"
	"encoding/json"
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

	for i := 1; i < authLockoutThreshold; i++ {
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
