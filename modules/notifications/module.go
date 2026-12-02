package notifications

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/Chemotion/ChemDesktop/core"
	"github.com/Chemotion/ChemDesktop/core/config"
)

type backoffState struct {
	currentDelay time.Duration
	nextPollAt   time.Time
}

// Module implements core.Module for durable stateless HTTPS polling of Chemotion notifications.
type Module struct {
	host  core.HostContext
	store *Store

	mu      sync.Mutex
	pollMu  sync.Mutex
	backoff map[string]backoffState
	nowFn   func() time.Time

	ctxMu  sync.RWMutex
	modCtx context.Context
	wg     sync.WaitGroup
	cancel context.CancelFunc
}

// New constructs the Notifications module bound to host.
func New(host core.HostContext) *Module {
	return &Module{
		host:    host,
		store:   NewStore(host.AppDataDir()),
		backoff: make(map[string]backoffState),
		nowFn:   time.Now,
		modCtx:  context.Background(),
	}
}

func (m *Module) runtimeCtx() context.Context {
	m.ctxMu.RLock()
	ctx := m.modCtx
	m.ctxMu.RUnlock()
	if ctx == nil {
		return context.Background()
	}
	return ctx
}

func (m *Module) Meta() core.ModuleMeta {
	return core.ModuleMeta{
		ID:          "notifications",
		Name:        "Notifications",
		Description: "Durable desktop notifications from paired Chemotion ELN instances.",
		Enabled:     config.IsModuleEnabled("notifications"),
	}
}

func (m *Module) TrayActions() []core.TrayAction {
	return []core.TrayAction{
		{
			ID:      "notifications.sync_now",
			Title:   "Sync Notifications Now",
			Tooltip: "Poll paired Chemotion ELN instances for new notifications",
			OnClick: func(ctx context.Context) {
				m.triggerPollAll(ctx, true)
			},
		},
		{
			ID:      "notifications.reconnect",
			Title:   "Reconnect ELN",
			Tooltip: "Re-authorize an expired Chemotion ELN notification token",
			Hidden:  true,
			OnClick: func(context.Context) {
				_ = m.openFirstExpiredReconnectURL()
			},
		},
	}
}

func (m *Module) HandleDeepLink(ctx context.Context, action string, query url.Values, _ string) error {
	switch strings.ToLower(strings.TrimSpace(action)) {
	case "", "pair":
		_, err := m.Pair(ctx, PairRequest{
			Origin:  query.Get("origin"),
			Name:    query.Get("name"),
			Account: query.Get("account"),
			Token:   query.Get("token"),
		}, true)
		return err
	default:
		return fmt.Errorf("unsupported notifications action %q", action)
	}
}

// PairRequest is what a pairing link (chemotion://notifications/pair?origin=…&token=…
// [&name=…][&account=…]) or the manual Pair dialog supplies.
type PairRequest struct {
	Origin  string
	Name    string
	Account string // optional: the ELN user, to pair several accounts on one ELN
	Token   string
}

// Pair stores a pairing secret in TokenStore and registers the ELN profile.
// Pairing the same ELN and account again (e.g. Reconnect) replaces its token.
func (m *Module) Pair(ctx context.Context, req PairRequest, pollNow bool) (config.NotificationProfile, error) {
	canonicalOrigin, hostLabel, err := NormalizeOrigin(req.Origin)
	if err != nil {
		return config.NotificationProfile{}, err
	}
	trimmedToken := strings.TrimSpace(req.Token)
	if trimmedToken == "" {
		return config.NotificationProfile{}, errors.New("pairing token is required")
	}
	account := strings.TrimSpace(req.Account)

	name := strings.TrimSpace(req.Name)
	if name == "" {
		name = hostLabel
		if account != "" {
			name = account + " @ " + hostLabel
		}
	}
	id := ProfileID(canonicalOrigin, account)

	if err := m.host.Tokens().Set(tokenKey(id), trimmedToken); err != nil {
		return config.NotificationProfile{}, err
	}

	prof, err := config.UpsertNotificationProfile(config.NotificationProfile{
		ID:        id,
		Name:      name,
		Origin:    canonicalOrigin,
		Account:   account,
		Status:    "connected",
		LastError: "",
	})
	if err != nil {
		return config.NotificationProfile{}, err
	}

	m.clearBackoff(id)
	m.refreshReconnectTray()
	m.host.SetStatus("Paired notifications with "+prof.Name, 100, "", false)
	m.host.MarkUpdated()
	m.host.Notify("Paired with "+prof.Name, prof.Origin)

	if pollNow {
		pollCtx := m.runtimeCtx()
		m.wg.Add(1)
		go func() {
			defer m.wg.Done()
			m.PollProfileNow(pollCtx, prof.ID)
		}()
	}
	return prof, nil
}

// Unpair deletes the stored token, profile configuration, and local notification history for profileID.
func (m *Module) Unpair(profileID string) error {
	profileID = strings.TrimSpace(profileID)
	if profileID == "" {
		return errors.New("profileId is required")
	}
	_ = m.host.Tokens().Delete(tokenKey(profileID))
	if err := config.DeleteNotificationProfile(profileID); err != nil {
		return err
	}
	_ = m.store.DeleteProfileItems(profileID)
	m.clearBackoff(profileID)
	m.refreshReconnectTray()
	m.host.SetStatus("Unpaired notification profile", 100, "", false)
	m.host.MarkUpdated()
	return nil
}

// maxParallelPolls caps how many ELNs are polled at the same time.
const maxParallelPolls = 4

// PollAll polls all non-expired paired ELN profiles (or forced profiles), up to
// maxParallelPolls at a time, so a slow or hanging ELN does not hold up the others.
// It returns once every profile's poll has finished; pollMu keeps rounds from
// overlapping.
func (m *Module) PollAll(ctx context.Context, force bool) {
	m.pollMu.Lock()
	defer m.pollMu.Unlock()

	nc := config.LoadNotificationConfig()
	slots := make(chan struct{}, maxParallelPolls)
	var wg sync.WaitGroup
	for _, prof := range nc.Profiles {
		slots <- struct{}{}
		wg.Add(1)
		go func(p config.NotificationProfile) {
			defer func() { <-slots; wg.Done() }()
			m.pollSingleProfile(ctx, p, force)
		}(prof)
	}
	wg.Wait()
}

// PollProfileNow polls a specific paired profile immediately.
func (m *Module) PollProfileNow(ctx context.Context, profileID string) bool {
	m.pollMu.Lock()
	defer m.pollMu.Unlock()

	nc := config.LoadNotificationConfig()
	for _, prof := range nc.Profiles {
		if prof.ID == profileID {
			m.pollSingleProfile(ctx, prof, true)
			return true
		}
	}
	return false
}

func (m *Module) triggerPollAll(_ context.Context, force bool) {
	pollCtx := m.runtimeCtx()
	m.wg.Add(1)
	go func() {
		defer m.wg.Done()
		m.PollAll(pollCtx, force)
	}()
}

func expiredProfiles() []config.NotificationProfile {
	nc := config.LoadNotificationConfig()
	var expired []config.NotificationProfile
	for _, p := range nc.Profiles {
		if strings.EqualFold(p.Status, "expired") {
			expired = append(expired, p)
		}
	}
	return expired
}

func (m *Module) refreshReconnectTray() {
	expired := expiredProfiles()
	switch len(expired) {
	case 0:
		m.host.UpdateTrayItem("notifications.reconnect", "Reconnect ELN", false)
	case 1:
		m.host.UpdateTrayItem("notifications.reconnect", "Reconnect "+expired[0].Name, true)
	default:
		m.host.UpdateTrayItem("notifications.reconnect", fmt.Sprintf("Reconnect (%d ELNs)", len(expired)), true)
	}
}

func (m *Module) openFirstExpiredReconnectURL() error {
	expired := expiredProfiles()
	switch len(expired) {
	case 0:
		return nil
	case 1:
		return m.host.OpenBrowserURL(pairPageURL(expired[0]))
	default:
		return m.host.OpenModuleTab("notifications")
	}
}

func (m *Module) Start(ctx context.Context) error {
	modCtx, cancel := context.WithCancel(ctx)
	m.ctxMu.Lock()
	m.modCtx = modCtx
	m.cancel = cancel
	m.ctxMu.Unlock()
	m.refreshReconnectTray()

	m.wg.Add(1)
	go func() {
		defer m.wg.Done()
		m.PollAll(modCtx, false)

		for {
			nc := config.LoadNotificationConfig()
			waitSec := config.ClampPollInterval(nc.PollIntervalSeconds)
			timer := time.NewTimer(time.Duration(waitSec) * time.Second)
			select {
			case <-modCtx.Done():
				timer.Stop()
				return
			case <-timer.C:
				m.PollAll(modCtx, false)
			}
		}
	}()
	return nil
}

func (m *Module) Shutdown(_ context.Context) error {
	m.ctxMu.RLock()
	cancel := m.cancel
	m.ctxMu.RUnlock()
	if cancel != nil {
		cancel()
	}
	m.wg.Wait()
	return nil
}

func (m *Module) RegisterRoutes(mux *http.ServeMux, wrap func(http.HandlerFunc) http.HandlerFunc) {
	mux.HandleFunc("/api/modules/notifications/state", wrap(m.handleState))
	mux.HandleFunc("/api/modules/notifications/pair", wrap(m.handlePair))
	mux.HandleFunc("/api/modules/notifications/unpair", wrap(m.handleUnpair))
	mux.HandleFunc("/api/modules/notifications/poll", wrap(m.handlePoll))
	mux.HandleFunc("/api/modules/notifications/ack", wrap(m.handleAck))
	mux.HandleFunc("/api/modules/notifications/open", wrap(m.handleOpenItem))
	mux.HandleFunc("/api/modules/notifications/reconnect", wrap(m.handleReconnect))
	mux.HandleFunc("/api/modules/notifications/settings", wrap(m.handleSettings))
}

func (m *Module) handleState(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}
	nc := config.LoadNotificationConfig()
	if nc.Profiles == nil {
		nc.Profiles = []config.NotificationProfile{}
	}
	items, err := m.store.List()
	if err != nil {
		http.Error(w, "Failed to load notifications", http.StatusInternalServerError)
		return
	}
	if items == nil {
		items = []NotificationItem{}
	}
	unread := 0
	for _, it := range items {
		if !it.Read {
			unread++
		}
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]interface{}{
		"profiles":            nc.Profiles,
		"items":               items,
		"unreadCount":         unread,
		"pollIntervalSeconds": nc.PollIntervalSeconds,
	})
}

func (m *Module) handlePair(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}
	var body struct {
		Origin  string `json:"origin"`
		Name    string `json:"name"`
		Account string `json:"account"`
		Token   string `json:"token"`
	}
	if err := core.DecodeJSONBody(r, &body, true); err != nil {
		http.Error(w, "Bad request", http.StatusBadRequest)
		return
	}
	prof, err := m.Pair(r.Context(), PairRequest{
		Origin:  body.Origin,
		Name:    body.Name,
		Account: body.Account,
		Token:   body.Token,
	}, false)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(prof)
}

func (m *Module) handleUnpair(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}
	var body struct {
		ProfileID string `json:"profileId"`
	}
	if err := core.DecodeJSONBody(r, &body, true); err != nil {
		http.Error(w, "Bad request", http.StatusBadRequest)
		return
	}
	if err := m.Unpair(body.ProfileID); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	w.WriteHeader(http.StatusOK)
}

func (m *Module) handlePoll(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}
	var body struct {
		ProfileID string `json:"profileId"`
	}
	if r.Body != nil {
		_ = core.DecodeJSONBody(r, &body, false)
	}
	if strings.TrimSpace(body.ProfileID) != "" {
		if !m.PollProfileNow(r.Context(), body.ProfileID) {
			http.Error(w, "Profile not found", http.StatusNotFound)
			return
		}
	} else {
		m.PollAll(r.Context(), true)
	}
	w.WriteHeader(http.StatusOK)
}

func (m *Module) handleAck(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}
	var body struct {
		ID        string `json:"id"`
		ProfileID string `json:"profileId"`
		All       bool   `json:"all"`
	}
	if err := core.DecodeJSONBody(r, &body, true); err != nil {
		http.Error(w, "Bad request", http.StatusBadRequest)
		return
	}
	if body.All {
		if err := m.store.MarkAllRead(); err != nil {
			http.Error(w, "Failed to update notifications", http.StatusInternalServerError)
			return
		}
		m.host.MarkUpdated()
		w.WriteHeader(http.StatusOK)
		return
	}
	if strings.TrimSpace(body.ID) == "" {
		http.Error(w, "Missing notification id", http.StatusBadRequest)
		return
	}
	changed, err := m.store.MarkRead(body.ProfileID, body.ID)
	if err != nil {
		http.Error(w, "Failed to update notification", http.StatusInternalServerError)
		return
	}
	if changed {
		m.host.MarkUpdated()
	}
	w.WriteHeader(http.StatusOK)
}

func (m *Module) handleOpenItem(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}
	var body struct {
		ID        string `json:"id"`
		ProfileID string `json:"profileId"`
	}
	if err := core.DecodeJSONBody(r, &body, true); err != nil || strings.TrimSpace(body.ID) == "" {
		http.Error(w, "Bad request", http.StatusBadRequest)
		return
	}
	item, ok, err := m.store.Find(body.ProfileID, body.ID)
	if err != nil {
		http.Error(w, "Failed to inspect notification", http.StatusInternalServerError)
		return
	}
	if !ok {
		http.Error(w, "Notification not found", http.StatusNotFound)
		return
	}

	_, _ = m.store.MarkRead(item.ProfileID, item.ID)
	m.host.MarkUpdated()

	target, urlErr := resolveSameOriginItemURL(item.Origin, item.URL)
	if urlErr != nil {
		http.Error(w, "Unsafe or invalid notification URL", http.StatusBadRequest)
		return
	}
	if err := m.host.OpenBrowserURL(target); err != nil {
		http.Error(w, "Unsafe or invalid notification URL", http.StatusBadRequest)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]string{"url": target})
}

func resolveSameOriginItemURL(profileOrigin, rawURL string) (string, error) {
	trimmed := strings.TrimSpace(rawURL)
	if trimmed == "" {
		return profileOrigin, nil
	}
	if strings.HasPrefix(trimmed, "//") {
		return "", errors.New("protocol-relative URL not allowed")
	}
	if strings.HasPrefix(trimmed, "/") {
		return strings.TrimRight(profileOrigin, "/") + trimmed, nil
	}
	origURL, err := url.Parse(strings.TrimSpace(profileOrigin))
	if err != nil || origURL.Host == "" {
		return "", errors.New("invalid profile origin")
	}
	parsed, err := url.Parse(trimmed)
	if err != nil || parsed.Host == "" {
		return "", errors.New("invalid notification URL")
	}
	if !strings.EqualFold(parsed.Scheme, origURL.Scheme) || !strings.EqualFold(parsed.Host, origURL.Host) {
		return "", errors.New("cross-origin notification URL forbidden")
	}
	return parsed.String(), nil
}

func (m *Module) handleReconnect(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}
	var body struct {
		ProfileID string `json:"profileId"`
	}
	if err := core.DecodeJSONBody(r, &body, true); err != nil || strings.TrimSpace(body.ProfileID) == "" {
		http.Error(w, "Bad request", http.StatusBadRequest)
		return
	}
	nc := config.LoadNotificationConfig()
	for _, p := range nc.Profiles {
		if p.ID == body.ProfileID {
			pairURL := pairPageURL(p)
			if err := m.host.OpenBrowserURL(pairURL); err != nil {
				http.Error(w, err.Error(), http.StatusBadRequest)
				return
			}
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(map[string]string{"url": pairURL})
			return
		}
	}
	http.Error(w, "Profile not found", http.StatusNotFound)
}

func (m *Module) handleSettings(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}
	var body struct {
		PollIntervalSeconds int `json:"pollIntervalSeconds"`
	}
	if err := core.DecodeJSONBody(r, &body, true); err != nil {
		http.Error(w, "Bad request", http.StatusBadRequest)
		return
	}
	saved, err := config.SaveNotificationPollInterval(body.PollIntervalSeconds)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]int{"pollIntervalSeconds": saved})
}
