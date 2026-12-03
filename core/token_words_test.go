package core

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"regexp"
	"testing"
)

func TestWordlistHasOnlyPlainUniqueWords(t *testing.T) {
	if len(wordlist) != 1295 {
		t.Fatalf("wordlist has %d words, want 1295 (EFF short list 1 without \"yo-yo\")", len(wordlist))
	}
	seen := make(map[string]bool, len(wordlist))
	valid := regexp.MustCompile(`^[a-z]+$`)
	for _, w := range wordlist {
		if !valid.MatchString(w) {
			t.Fatalf("word %q is not plain lowercase letters", w)
		}
		if seen[w] {
			t.Fatalf("duplicate word %q", w)
		}
		seen[w] = true
	}
}

func TestGenerateAccessTokenShape(t *testing.T) {
	shape := regexp.MustCompile(`^[a-z]+(-[a-z]+){3}$`)
	seen := map[string]bool{}
	for i := 0; i < 50; i++ {
		tok, err := generateAccessToken()
		if err != nil {
			t.Fatalf("generateAccessToken: %v", err)
		}
		if !shape.MatchString(tok) {
			t.Fatalf("token %q is not four dash-joined words", tok)
		}
		if normalizeAccessToken(tok) != tok {
			t.Fatalf("token %q is not already normalized", tok)
		}
		seen[tok] = true
	}
	if len(seen) < 49 {
		t.Fatalf("only %d distinct tokens in 50 draws", len(seen))
	}
}

func TestNormalizeAccessToken(t *testing.T) {
	cases := map[string]string{
		"acid-zoom-crane-jolt":       "acid-zoom-crane-jolt",
		"  Acid Zoom  crane_JOLT \n": "acid-zoom-crane-jolt",
		"acid--zoom-crane-jolt-":     "acid-zoom-crane-jolt",
		"acid\tzoom crane-jolt":      "acid-zoom-crane-jolt",
		"":                           "",
		"   ":                        "",
	}
	for in, want := range cases {
		if got := normalizeAccessToken(in); got != want {
			t.Errorf("normalizeAccessToken(%q) = %q, want %q", in, got, want)
		}
	}
}

// Typed on the login screen with spaces and capitals, the token still logs in.
func TestExchangeAcceptsHandTypedToken(t *testing.T) {
	sa, handler, _ := setupTestAuthMux(t)
	typed := " " + regexp.MustCompile(`-`).ReplaceAllString(sa.PairingToken(), " ") + " "
	typed = string(bytes.ToUpper([]byte(typed[:3]))) + typed[3:]

	body, _ := json.Marshal(map[string]string{"token": typed})
	req := httptest.NewRequest(http.MethodPost, "/api/core/auth/exchange", bytes.NewReader(body))
	req.Host = "127.0.0.1:" + DefaultPort
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Requested-With", "ChemDesktop")
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("exchange with %q = %d, want 200: %s", typed, rec.Code, rec.Body.String())
	}
}
