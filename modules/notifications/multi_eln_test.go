package notifications

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Chemotion/ChemDesktop/core/config"
)

// mockELN serves /services/api/notifications, answering each known token with one
// notification titled after its account. Any other token gets 401.
type mockELN struct {
	srv     *httptest.Server
	tokens  atomic.Value // map[string]string: token -> account label
	hang    atomic.Bool  // when set, requests block until release is closed
	release chan struct{}
	polled  atomic.Int32
}

func newMockELN(t *testing.T, tokens map[string]string) *mockELN {
	t.Helper()
	e := &mockELN{release: make(chan struct{})}
	e.tokens.Store(tokens)
	e.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/services/api/notifications" {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		if e.hang.Load() {
			select {
			case <-e.release:
			case <-r.Context().Done():
				return
			}
		}
		e.polled.Add(1)
		label, ok := e.tokens.Load().(map[string]string)[strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")]
		if !ok {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		// Every account uses the same notification id: accounts must not dedupe each other.
		_ = json.NewEncoder(w).Encode(map[string]interface{}{
			"items": []map[string]interface{}{
				{"id": "n1", "title": "For " + label, "url": "/samples/1", "createdAt": "2026-12-02T10:00:00Z"},
			},
		})
	}))
	t.Cleanup(e.srv.Close)
	return e
}

func (e *mockELN) setTokens(tokens map[string]string) { e.tokens.Store(tokens) }

func pairViaLink(t *testing.T, mod *Module, origin, account, token string) {
	t.Helper()
	q := url.Values{"origin": {origin}, "token": {token}}
	if account != "" {
		q.Set("account", account)
	}
	if err := mod.HandleDeepLink(context.Background(), "pair", q, "chemotion://notifications/pair?"+q.Encode()); err != nil {
		t.Fatalf("pair %s (%s): %v", origin, account, err)
	}
	mod.wg.Wait() // let Pair's background first poll finish
}

func profileFor(t *testing.T, origin, account string) config.NotificationProfile {
	t.Helper()
	canonical, _, err := NormalizeOrigin(origin)
	if err != nil {
		t.Fatal(err)
	}
	id := ProfileID(canonical, account)
	for _, p := range config.LoadNotificationConfig().Profiles {
		if p.ID == id {
			return p
		}
	}
	t.Fatalf("no profile for %s account %q", origin, account)
	return config.NotificationProfile{}
}

func itemTitlesByProfile(t *testing.T, mod *Module) map[string][]string {
	t.Helper()
	items, err := mod.store.List()
	if err != nil {
		t.Fatal(err)
	}
	out := map[string][]string{}
	for _, it := range items {
		out[it.ProfileID] = append(out[it.ProfileID], it.Title)
	}
	return out
}

// Two ELNs, one of them with two accounts: pairing, separate tokens and items,
// parallel polling past a hanging ELN, per-account expiry and Reconnect, unpairing.
func TestMultipleELNsAndAccounts(t *testing.T) {
	mod, host, mux := initNotifEnv(t)

	elnA := newMockELN(t, map[string]string{"tok-a": "lab A"})
	elnB := newMockELN(t, map[string]string{"tok-alice": "alice", "tok-bob": "bob"})

	// ELN A without an account (as today), ELN B with two accounts: one through a
	// pairing link, one through the manual Pair dialog.
	pairViaLink(t, mod, elnA.srv.URL, "", "tok-a")
	pairViaLink(t, mod, elnB.srv.URL, "alice@lab.org", "tok-alice")
	if rec := doJSONReq(t, mux, http.MethodPost, "/api/modules/notifications/pair", map[string]string{
		"origin": elnB.srv.URL, "account": "bob", "token": "tok-bob",
	}); rec.Code != http.StatusOK {
		t.Fatalf("manual pair bob: %d %s", rec.Code, rec.Body.String())
	}

	profA := profileFor(t, elnA.srv.URL, "")
	alice := profileFor(t, elnB.srv.URL, "alice@lab.org")
	bob := profileFor(t, elnB.srv.URL, "bob")
	if n := len(config.LoadNotificationConfig().Profiles); n != 3 {
		t.Fatalf("got %d profiles, want 3 (ELN A, alice and bob on ELN B)", n)
	}
	canonicalA, _, _ := NormalizeOrigin(elnA.srv.URL)
	if profA.ID != ProfileIDFromOrigin(canonicalA) {
		t.Fatalf("account-less profile ID %s changed; existing pairings would be orphaned", profA.ID)
	}
	if alice.ID == bob.ID || alice.Account != "alice@lab.org" || bob.Account != "bob" {
		t.Fatalf("accounts not kept apart: alice=%+v bob=%+v", alice, bob)
	}
	if !strings.Contains(alice.Name, "alice@lab.org") {
		t.Fatalf("default name %q should mention the account", alice.Name)
	}
	for id, want := range map[string]string{profA.ID: "tok-a", alice.ID: "tok-alice", bob.ID: "tok-bob"} {
		if got, _ := host.Tokens().Get(tokenKey(id)); got != want {
			t.Fatalf("token for %s = %q, want %q", id, got, want)
		}
	}

	// Pairing the same account again (Reconnect) replaces its token, not adds a profile.
	elnB.setTokens(map[string]string{"tok-alice-2": "alice", "tok-bob": "bob"})
	pairViaLink(t, mod, elnB.srv.URL, "ALICE@lab.org", "tok-alice-2")
	if n := len(config.LoadNotificationConfig().Profiles); n != 3 {
		t.Fatalf("re-pairing alice made %d profiles, want 3", n)
	}
	if got, _ := host.Tokens().Get(tokenKey(alice.ID)); got != "tok-alice-2" {
		t.Fatalf("alice's token after re-pairing = %q", got)
	}

	// ELN A hangs; ELN B's accounts must still be polled meanwhile.
	elnA.hang.Store(true)
	done := make(chan struct{})
	go func() {
		mod.PollAll(context.Background(), true)
		close(done)
	}()
	deadline := time.Now().Add(5 * time.Second)
	for {
		titles := itemTitlesByProfile(t, mod)
		if len(titles[alice.ID]) == 1 && len(titles[bob.ID]) == 1 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("ELN B was not polled while ELN A hung: polling is not parallel")
		}
		time.Sleep(20 * time.Millisecond)
	}
	select {
	case <-done:
		t.Fatal("PollAll returned while ELN A was still hanging")
	default:
	}
	close(elnA.release)
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("PollAll did not finish after ELN A answered")
	}

	titles := itemTitlesByProfile(t, mod)
	want := map[string]string{profA.ID: "For lab A", alice.ID: "For alice", bob.ID: "For bob"}
	for id, title := range want {
		if len(titles[id]) != 1 || titles[id][0] != title {
			t.Fatalf("items for %s = %v, want [%q] (all: %v)", id, titles[id], title, titles)
		}
	}

	// Bob's token is revoked: only bob expires, and Reconnect asks the ELN for bob.
	elnB.setTokens(map[string]string{"tok-alice-2": "alice"})
	mod.PollAll(context.Background(), true)
	if s := profileFor(t, elnB.srv.URL, "bob").Status; s != "expired" {
		t.Fatalf("bob status = %q, want expired", s)
	}
	if s := profileFor(t, elnA.srv.URL, "").Status; s != "connected" {
		t.Fatalf("ELN A status = %q, want connected", s)
	}
	if s := profileFor(t, elnB.srv.URL, "alice@lab.org").Status; s != "connected" {
		t.Fatalf("alice status = %q, want connected", s)
	}
	rec := doJSONReq(t, mux, http.MethodPost, "/api/modules/notifications/reconnect", map[string]string{"profileId": bob.ID})
	if rec.Code != http.StatusOK || !strings.HasSuffix(strings.TrimSpace(rec.Body.String()), `/services/notifications/pair?account=bob"}`) {
		t.Fatalf("reconnect bob: %d %s", rec.Code, rec.Body.String())
	}

	// Unpairing alice leaves bob and ELN A, with their items.
	if rec := doJSONReq(t, mux, http.MethodPost, "/api/modules/notifications/unpair", map[string]string{"profileId": alice.ID}); rec.Code != http.StatusOK {
		t.Fatalf("unpair alice: %d %s", rec.Code, rec.Body.String())
	}
	if n := len(config.LoadNotificationConfig().Profiles); n != 2 {
		t.Fatalf("after unpairing alice: %d profiles, want 2", n)
	}
	titles = itemTitlesByProfile(t, mod)
	if len(titles[alice.ID]) != 0 || len(titles[bob.ID]) != 1 || len(titles[profA.ID]) != 1 {
		t.Fatalf("items after unpairing alice: %v", titles)
	}
	if got, _ := host.Tokens().Get(tokenKey(alice.ID)); got != "" {
		t.Fatal("alice's token was not deleted")
	}
}
