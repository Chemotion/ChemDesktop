package core

import (
	"crypto/rand"
	"crypto/subtle"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"log"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/Chemotion/ChemDesktop/core/config"
)

const (
	sessionCookieName    = "chemdesktop_session"
	sessionTokenFileName = "session.token"
)

// Per-IP auth failure lockout (same design as chemOrc's GUI server).
//
// Each IP gets a budget of authFailureThreshold failures per authFailureWindow.
// Using it up locks the IP out for authLockoutBase, doubling with each further
// lockout up to authLockoutMax; the escalation is forgotten after
// authLockoutMemory without a lockout.
//
// The lockout applies to every request from a locked-out IP, valid credentials
// included. Letting valid credentials through would make the lockout an oracle:
// a wrong guess answers 429 and a right one 200, so guessing could continue at
// any rate. With ~41-bit four-word access tokens, the lockout is what keeps
// guessing infeasible.
//
// A stale tab left open from a previous run is the benign source of failures
// (all local clients share 127.0.0.1): the frontend stops calling the API after
// its first 401 and shows the login gate, so it stays far below the budget.
//
// Only a successful login (token exchange) clears the failure count, not every
// authenticated request: the UI polls twice a second, and clearing the count on
// each poll would hand a guesser a fresh budget just as often.
const (
	authFailureThreshold = 10
	authFailureWindow    = time.Minute
	authLockoutBase      = 30 * time.Second
	authLockoutMax       = 15 * time.Minute
	authLockoutMemory    = time.Hour
)

type authFailureState struct {
	count       int       // failures in the current window
	windowStart time.Time // start of the current window
	lockouts    int       // lockouts since the memory window began
	lastLockout time.Time
	lockedUntil time.Time
}

// SessionAuth secures local BFF API requests using a per-run pairing token
// written to <AppDataDir>/session.token (0600) and an HttpOnly SameSite=Strict
// browser session cookie obtained via POST /api/core/auth/exchange.
type SessionAuth struct {
	pairingToken  string
	sessionCookie string
	tokenFile     string

	mu       sync.Mutex
	failures map[string]*authFailureState
	nowFn    func() time.Time
}

func defaultSessionTokenPath() string {
	return filepath.Join(config.GetAppDataDir(), sessionTokenFileName)
}

func generateRandomToken() (string, error) {
	buf := make([]byte, 32)
	if _, err := rand.Read(buf); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(buf), nil
}

// NewSessionAuth creates a SessionAuth instance persisting the pairing token under tokenFile.
func NewSessionAuth(tokenFile string) (*SessionAuth, error) {
	if strings.TrimSpace(tokenFile) == "" {
		tokenFile = defaultSessionTokenPath()
	}
	pairingToken, err := generateAccessToken()
	if err != nil {
		return nil, fmt.Errorf("generate access token: %w", err)
	}
	sessionCookie, err := generateRandomToken()
	if err != nil {
		return nil, fmt.Errorf("generate session cookie: %w", err)
	}

	dir := filepath.Dir(tokenFile)
	if err := os.MkdirAll(dir, 0700); err != nil {
		return nil, fmt.Errorf("create session token directory: %w", err)
	}
	tmpPath := fmt.Sprintf("%s.tmp.%d", tokenFile, time.Now().UnixNano())
	if err := os.WriteFile(tmpPath, []byte(pairingToken+"\n"), 0600); err != nil {
		return nil, fmt.Errorf("write temporary session token: %w", err)
	}
	_ = os.Chmod(tmpPath, 0600)
	if err := os.Rename(tmpPath, tokenFile); err != nil {
		_ = os.Remove(tmpPath)
		return nil, fmt.Errorf("persist session token: %w", err)
	}
	_ = os.Chmod(tokenFile, 0600)

	return &SessionAuth{
		pairingToken:  pairingToken,
		sessionCookie: sessionCookie,
		tokenFile:     tokenFile,
		failures:      make(map[string]*authFailureState),
		nowFn:         time.Now,
	}, nil
}

// PairingToken returns the per-run access token: four dash-joined words that the
// browser exchanges for the session cookie (via ?token= or the login screen) and
// that CLI/forwarder clients send as a Bearer token.
func (a *SessionAuth) PairingToken() string {
	if a == nil {
		return ""
	}
	return a.pairingToken
}

// DashboardURL returns the authenticated dashboard URL for browser launches.
func (a *SessionAuth) DashboardURL(baseURL string) string {
	base := strings.TrimRight(baseURL, "/")
	if a == nil || a.pairingToken == "" {
		return base
	}
	return fmt.Sprintf("%s/?token=%s", base, a.pairingToken)
}

// Cleanup removes the persisted pairing token file on clean shutdown.
func (a *SessionAuth) Cleanup() {
	if a == nil {
		return
	}
	if a.tokenFile != "" {
		_ = os.Remove(a.tokenFile)
	}
}

// ReadSessionTokenFile reads the per-run pairing token for an active ChemDesktop instance.
func ReadSessionTokenFile(path string) (string, error) {
	if strings.TrimSpace(path) == "" {
		path = defaultSessionTokenPath()
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return "", err
	}
	tok := strings.TrimSpace(string(data))
	if tok == "" {
		return "", fmt.Errorf("empty session token file %q", path)
	}
	return tok, nil
}

func clientIP(remoteAddr string) string {
	host, _, err := net.SplitHostPort(strings.TrimSpace(remoteAddr))
	if err != nil || host == "" {
		return strings.TrimSpace(remoteAddr)
	}
	return host
}

func constantTimeEquals(a, b string) bool {
	if a == "" || b == "" {
		return false
	}
	return subtle.ConstantTimeCompare([]byte(a), []byte(b)) == 1
}

// checkLockout reports whether ip is in a lockout cooldown, and for how long.
func (a *SessionAuth) checkLockout(ip string) (bool, time.Duration) {
	a.mu.Lock()
	defer a.mu.Unlock()

	st, ok := a.failures[ip]
	if !ok {
		return false, 0
	}
	now := a.nowFn()
	if st.lockedUntil.After(now) {
		return true, st.lockedUntil.Sub(now)
	}
	if now.Sub(st.windowStart) > authFailureWindow && now.Sub(st.lastLockout) > authLockoutMemory {
		delete(a.failures, ip)
	}
	return false, 0
}

// recordFailure counts a failed attempt in ip's current window. When that uses up
// the window's budget it starts a lockout and returns its duration, else 0.
func (a *SessionAuth) recordFailure(ip string) time.Duration {
	a.mu.Lock()
	defer a.mu.Unlock()

	now := a.nowFn()
	st, ok := a.failures[ip]
	if !ok {
		st = &authFailureState{}
		a.failures[ip] = st
	}
	if now.Sub(st.windowStart) > authFailureWindow {
		st.count, st.windowStart = 0, now
	}
	st.count++
	if st.count < authFailureThreshold {
		return 0
	}
	if now.Sub(st.lastLockout) > authLockoutMemory {
		st.lockouts = 0
	}
	cooldown := authLockoutBase << uint(min(st.lockouts, 5))
	if cooldown > authLockoutMax {
		cooldown = authLockoutMax
	}
	st.lockouts++
	st.lastLockout = now
	st.lockedUntil = now.Add(cooldown)
	st.count, st.windowStart = 0, now
	return cooldown
}

// resetFailures clears ip's failure state after a successful login.
func (a *SessionAuth) resetFailures(ip string) {
	a.mu.Lock()
	delete(a.failures, ip)
	a.mu.Unlock()
}

func writeAuthLockout(w http.ResponseWriter, remaining time.Duration) {
	secs := int(remaining.Seconds())
	if secs < 1 {
		secs = 1
	}
	w.Header().Set("Retry-After", strconv.Itoa(secs))
	http.Error(w, "Too Many Requests", http.StatusTooManyRequests)
}

func (a *SessionAuth) isRequestAuthenticated(r *http.Request) bool {
	if authHeader := r.Header.Get("Authorization"); authHeader != "" {
		const prefix = "Bearer "
		if len(authHeader) > len(prefix) && strings.EqualFold(authHeader[:len(prefix)], prefix) {
			bearer := strings.TrimSpace(authHeader[len(prefix):])
			if constantTimeEquals(bearer, a.pairingToken) {
				return true
			}
		}
	}

	if cookie, err := r.Cookie(sessionCookieName); err == nil {
		if constantTimeEquals(cookie.Value, a.sessionCookie) {
			return true
		}
	}

	return false
}

// RegisterRoutes registers session authentication endpoints on mux.
func (a *SessionAuth) RegisterRoutes(mux *http.ServeMux) {
	mux.HandleFunc("/api/core/auth/exchange", a.handleExchange)
}

func (a *SessionAuth) handleExchange(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}

	var req struct {
		Token string `json:"token"`
	}
	if err := DecodeJSONBody(r, &req, true); err != nil {
		http.Error(w, "Invalid request body", http.StatusBadRequest)
		return
	}

	// Lockout first, for valid tokens too (see the lockout comment above).
	ip := clientIP(r.RemoteAddr)
	if locked, remaining := a.checkLockout(ip); locked {
		writeAuthLockout(w, remaining)
		return
	}
	if !constantTimeEquals(normalizeAccessToken(req.Token), a.pairingToken) {
		if lockDur := a.recordFailure(ip); lockDur > 0 {
			writeAuthLockout(w, lockDur)
			return
		}
		http.Error(w, "Unauthorized", http.StatusUnauthorized)
		return
	}

	a.resetFailures(ip)
	// Shown on the console (and in the log, which is fine: no token in it), so
	// whoever started ChemDesktop sees each browser login as it happens.
	log.Println("Login successful: a browser tab is now logged in to ChemDesktop.")
	http.SetCookie(w, &http.Cookie{
		Name:     sessionCookieName,
		Value:    a.sessionCookie,
		Path:     "/",
		HttpOnly: true,
		SameSite: http.SameSiteStrictMode,
	})
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]bool{"ok": true})
}

// Middleware enforces session/token authentication on all /api/* endpoints
// (except /api/core/auth/exchange which validates the pairing token directly).
func (a *SessionAuth) Middleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.HasPrefix(r.URL.Path, "/api/") || r.URL.Path == "/api/core/auth/exchange" {
			next.ServeHTTP(w, r)
			return
		}

		// Lockout first, for valid credentials too (see the lockout comment above).
		ip := clientIP(r.RemoteAddr)
		if locked, remaining := a.checkLockout(ip); locked {
			writeAuthLockout(w, remaining)
			return
		}
		if a.isRequestAuthenticated(r) {
			next.ServeHTTP(w, r)
			return
		}
		if lockDur := a.recordFailure(ip); lockDur > 0 {
			writeAuthLockout(w, lockDur)
			return
		}
		http.Error(w, "Unauthorized", http.StatusUnauthorized)
	})
}
