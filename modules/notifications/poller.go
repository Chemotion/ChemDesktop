package notifications

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/Chemotion/ChemDesktop/core/config"
)

const (
	coalesceThreshold  = 4
	maxBackoff         = 10 * time.Minute
	pollRequestTimeout = 30 * time.Second
)

// NormalizeOrigin validates and canonicalizes a paired ELN base URL.
// HTTPS is required everywhere except http://localhost and http://127.0.0.1 for local development.
func NormalizeOrigin(rawOrigin string) (origin string, host string, err error) {
	trimmed := strings.TrimSpace(rawOrigin)
	if trimmed == "" {
		return "", "", errors.New("origin URL is required")
	}
	u, err := url.Parse(trimmed)
	if err != nil || u.Host == "" {
		return "", "", errors.New("invalid origin URL")
	}
	scheme := strings.ToLower(u.Scheme)
	hostname := strings.ToLower(u.Hostname())
	switch scheme {
	case "https":
	case "http":
		if hostname != "localhost" && hostname != "127.0.0.1" {
			return "", "", errors.New("https:// is required for non-localhost ELN origins")
		}
	default:
		return "", "", fmt.Errorf("unsupported origin scheme %q", u.Scheme)
	}
	canonical := scheme + "://" + strings.ToLower(u.Host)
	return canonical, u.Host, nil
}

// ProfileIDFromOrigin derives a stable, safe identifier for a canonical ELN origin.
func ProfileIDFromOrigin(canonicalOrigin string) string {
	sum := sha256.Sum256([]byte(strings.ToLower(canonicalOrigin)))
	return "eln_" + hex.EncodeToString(sum[:8])
}

// ProfileID identifies one paired account on an ELN. Without an account it is
// ProfileIDFromOrigin, so profiles paired before accounts existed keep their ID,
// token and history. Accounts compare case-insensitively.
func ProfileID(canonicalOrigin, account string) string {
	account = strings.ToLower(strings.TrimSpace(account))
	if account == "" {
		return ProfileIDFromOrigin(canonicalOrigin)
	}
	sum := sha256.Sum256([]byte(strings.ToLower(canonicalOrigin) + "\n" + account))
	return "eln_" + hex.EncodeToString(sum[:8])
}

// pairPageURL is the ELN page that (re)issues a notification token. For a
// named account it passes ?account= so the ELN can pair the same account again.
func pairPageURL(prof config.NotificationProfile) string {
	u := strings.TrimRight(prof.Origin, "/") + "/services/notifications/pair"
	if acc := strings.TrimSpace(prof.Account); acc != "" {
		u += "?account=" + url.QueryEscape(acc)
	}
	return u
}

func tokenKey(profileID string) string {
	return "notifications:" + profileID
}

type pollResponsePayload struct {
	Items      []IncomingItem `json:"items"`
	NextCursor string         `json:"nextCursor"`
}

func decodePollResponse(body io.Reader) ([]IncomingItem, string, error) {
	raw, err := io.ReadAll(io.LimitReader(body, 2<<20))
	if err != nil {
		return nil, "", err
	}
	trimmed := strings.TrimSpace(string(raw))
	if trimmed == "" {
		return nil, "", nil
	}
	if strings.HasPrefix(trimmed, "[") {
		var list []IncomingItem
		if err := json.Unmarshal([]byte(trimmed), &list); err != nil {
			return nil, "", err
		}
		var nextCur string
		if len(list) > 0 {
			nextCur = string(list[len(list)-1].ID)
		}
		return list, nextCur, nil
	}
	var obj pollResponsePayload
	if err := json.Unmarshal([]byte(trimmed), &obj); err != nil {
		return nil, "", err
	}
	nextCur := strings.TrimSpace(obj.NextCursor)
	if nextCur == "" && len(obj.Items) > 0 {
		nextCur = string(obj.Items[len(obj.Items)-1].ID)
	}
	return obj.Items, nextCur, nil
}

func (m *Module) pollSingleProfile(ctx context.Context, prof config.NotificationProfile, force bool) {
	if !force && strings.EqualFold(prof.Status, "expired") {
		return
	}

	m.mu.Lock()
	bs := m.backoff[prof.ID]
	if !force && !bs.nextPollAt.IsZero() && m.nowFn().Before(bs.nextPollAt) {
		m.mu.Unlock()
		return
	}
	m.mu.Unlock()

	token, err := m.host.Tokens().Get(tokenKey(prof.ID))
	if err != nil || strings.TrimSpace(token) == "" {
		_ = config.UpdateNotificationProfileState(prof.ID, "", prof.ETag, "expired", "", "Pairing token missing — reconnect required")
		m.refreshReconnectTray()
		return
	}

	reqURL := prof.Origin + "/services/api/notifications"
	if strings.TrimSpace(prof.Cursor) != "" {
		reqURL += "?after=" + url.QueryEscape(prof.Cursor)
	}

	reqCtx, cancel := context.WithTimeout(ctx, pollRequestTimeout)
	defer cancel()

	req, err := http.NewRequestWithContext(reqCtx, http.MethodGet, reqURL, nil)
	if err != nil {
		redErr := m.host.RedactError(err, token)
		_ = config.UpdateNotificationProfileState(prof.ID, "", prof.ETag, "error", "", redErr.Error())
		return
	}
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", m.host.ClientInfo())
	if strings.TrimSpace(prof.ETag) != "" {
		req.Header.Set("If-None-Match", prof.ETag)
	}

	resp, err := m.host.HTTPClient().Do(req)
	if err != nil {
		redErr := m.host.RedactError(err, token)
		log.Printf("notifications: poll %s failed: %v", prof.Name, redErr)
		m.recordPollOffline(prof, redErr.Error())
		return
	}
	defer resp.Body.Close()

	nowStr := m.nowFn().UTC().Format(time.RFC3339)

	switch resp.StatusCode {
	case http.StatusNotModified:
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
		m.clearBackoff(prof.ID)
		etag := prof.ETag
		if hdrTag := strings.TrimSpace(resp.Header.Get("ETag")); hdrTag != "" {
			etag = hdrTag
		}
		_ = config.UpdateNotificationProfileState(prof.ID, "", etag, "connected", nowStr, "")
		m.refreshReconnectTray()

	case http.StatusOK:
		items, nextCur, decErr := decodePollResponse(resp.Body)
		if decErr != nil {
			log.Printf("notifications: decode response from %s failed: %v", prof.Name, decErr)
			m.recordPollOffline(prof, "invalid JSON payload from server")
			return
		}
		m.clearBackoff(prof.ID)

		etag := strings.TrimSpace(resp.Header.Get("ETag"))
		_ = config.UpdateNotificationProfileState(prof.ID, nextCur, etag, "connected", nowStr, "")
		m.refreshReconnectTray()

		added, mergeErr := m.store.Merge(prof.ID, prof.Name, prof.Origin, items)
		if mergeErr != nil {
			log.Printf("notifications: store merge failed: %v", mergeErr)
			return
		}
		if len(added) > 0 {
			m.host.MarkUpdated()
			m.dispatchDesktopNotifications(prof, added)
		}

	case http.StatusUnauthorized, http.StatusForbidden:
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
		wasExpired := strings.EqualFold(prof.Status, "expired")
		_ = config.UpdateNotificationProfileState(prof.ID, "", prof.ETag, "expired", nowStr, "Session expired — click Reconnect")
		m.refreshReconnectTray()
		if !wasExpired {
			m.host.MarkUpdated()
			m.host.Notify(prof.Name+" session expired", "Open ChemDesktop or click Reconnect in the tray.")
		}

	default:
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
		m.recordPollOffline(prof, fmt.Sprintf("HTTP %d from server", resp.StatusCode))
	}
}

func (m *Module) dispatchDesktopNotifications(prof config.NotificationProfile, added []NotificationItem) {
	if len(added) >= coalesceThreshold {
		latest := added[0]
		for _, it := range added[1:] {
			if isNewerTimestamp(it.CreatedAt, latest.CreatedAt) {
				latest = it
			}
		}
		title := fmt.Sprintf("%d new notifications from %s", len(added), prof.Name)
		body := latest.Title
		if latest.Body != "" {
			body += " — " + latest.Body
		}
		m.host.Notify(title, body)
		return
	}

	for _, it := range added {
		m.host.Notify(it.Title, it.Body)
	}
}

func (m *Module) recordPollOffline(prof config.NotificationProfile, errMsg string) {
	nc := config.LoadNotificationConfig()
	baseInterval := time.Duration(nc.PollIntervalSeconds) * time.Second
	if baseInterval <= 0 {
		baseInterval = config.DefaultPollIntervalSec * time.Second
	}

	m.mu.Lock()
	bs := m.backoff[prof.ID]
	if bs.currentDelay == 0 {
		bs.currentDelay = baseInterval
	} else {
		bs.currentDelay *= 2
	}
	if bs.currentDelay > maxBackoff {
		bs.currentDelay = maxBackoff
	}
	bs.nextPollAt = m.nowFn().Add(bs.currentDelay)
	m.backoff[prof.ID] = bs
	m.mu.Unlock()

	_ = config.UpdateNotificationProfileState(prof.ID, "", prof.ETag, "offline", "", errMsg)
}

func (m *Module) clearBackoff(profileID string) {
	m.mu.Lock()
	delete(m.backoff, profileID)
	m.mu.Unlock()
}
