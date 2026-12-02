package notifications

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	notificationsFileName = "notifications.json"
	maxStoredItems        = 200
)

// FlexID parses either a JSON string or JSON number into a string identifier.
type FlexID string

func (f *FlexID) UnmarshalJSON(data []byte) error {
	trimmed := strings.TrimSpace(string(data))
	if trimmed == "" || trimmed == "null" {
		*f = ""
		return nil
	}
	if strings.HasPrefix(trimmed, `"`) {
		var s string
		if err := json.Unmarshal(data, &s); err != nil {
			return err
		}
		*f = FlexID(s)
		return nil
	}
	var num json.Number
	if err := json.Unmarshal(data, &num); err == nil {
		*f = FlexID(num.String())
		return nil
	}
	return errors.New("invalid notification id")
}

// IncomingItem mirrors a notification record returned by GET /services/api/notifications.
type IncomingItem struct {
	ID        FlexID `json:"id"`
	Title     string `json:"title"`
	Body      string `json:"body"`
	Message   string `json:"message,omitempty"`
	URL       string `json:"url,omitempty"`
	CreatedAt string `json:"createdAt,omitempty"`
	LegacyTS  string `json:"created_at,omitempty"`
}

// NotificationItem is a stored ChemDesktop notification entry.
type NotificationItem struct {
	ID          string `json:"id"`
	ProfileID   string `json:"profileId"`
	ProfileName string `json:"profileName"`
	Origin      string `json:"origin"`
	Title       string `json:"title"`
	Body        string `json:"body"`
	URL         string `json:"url,omitempty"`
	CreatedAt   string `json:"createdAt"`
	Read        bool   `json:"read"`
}

// Store persists notification history in <AppDataDir>/notifications.json (0600).
type Store struct {
	mu   sync.Mutex
	path string
}

func NewStore(appDataDir string) *Store {
	return &Store{
		path: filepath.Join(appDataDir, notificationsFileName),
	}
}

func (s *Store) loadLocked() ([]NotificationItem, error) {
	data, err := os.ReadFile(s.path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, nil
		}
		return nil, err
	}
	if len(strings.TrimSpace(string(data))) == 0 {
		return nil, nil
	}
	var items []NotificationItem
	if err := json.Unmarshal(data, &items); err != nil {
		return nil, err
	}
	return items, nil
}

func (s *Store) saveLocked(items []NotificationItem) error {
	if err := os.MkdirAll(filepath.Dir(s.path), 0700); err != nil {
		return err
	}
	if items == nil {
		items = []NotificationItem{}
	}
	data, err := json.MarshalIndent(items, "", "  ")
	if err != nil {
		return err
	}

	tmp, err := os.CreateTemp(filepath.Dir(s.path), "notifications-*.tmp")
	if err != nil {
		return err
	}
	tmpPath := tmp.Name()
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		_ = os.Remove(tmpPath)
		return err
	}
	_ = tmp.Chmod(0600)
	if err := tmp.Close(); err != nil {
		_ = os.Remove(tmpPath)
		return err
	}
	if err := os.Rename(tmpPath, s.path); err != nil {
		_ = os.Remove(tmpPath)
		return err
	}
	_ = os.Chmod(s.path, 0600)
	return nil
}

// isNewerTimestamp compares two timestamps descending (newer first), parsing RFC3339Nano when valid.
func isNewerTimestamp(a, b string) bool {
	ta, errA := time.Parse(time.RFC3339Nano, strings.TrimSpace(a))
	tb, errB := time.Parse(time.RFC3339Nano, strings.TrimSpace(b))
	if errA == nil && errB == nil {
		return ta.After(tb)
	}
	return a > b
}

func sortAndCapItems(items []NotificationItem) []NotificationItem {
	sort.SliceStable(items, func(i, j int) bool {
		return isNewerTimestamp(items[i].CreatedAt, items[j].CreatedAt)
	})
	if len(items) > maxStoredItems {
		items = items[:maxStoredItems]
	}
	return items
}

func (s *Store) List() ([]NotificationItem, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	items, err := s.loadLocked()
	if err != nil {
		return nil, err
	}
	out := make([]NotificationItem, len(items))
	copy(out, items)
	return out, nil
}

func (s *Store) Merge(profileID, profileName, origin string, incoming []IncomingItem) ([]NotificationItem, error) {
	if len(incoming) == 0 {
		return nil, nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()

	existing, err := s.loadLocked()
	if err != nil {
		return nil, err
	}

	seen := make(map[string]struct{}, len(existing))
	for _, it := range existing {
		seen[it.ProfileID+"\x00"+it.ID] = struct{}{}
	}

	var added []NotificationItem
	nowStr := time.Now().UTC().Format(time.RFC3339)

	for idx, inc := range incoming {
		id := strings.TrimSpace(string(inc.ID))
		if id == "" {
			id = nowStr + "-" + strconv.Itoa(idx)
		}
		key := profileID + "\x00" + id
		if _, dup := seen[key]; dup {
			continue
		}
		seen[key] = struct{}{}

		title := strings.TrimSpace(inc.Title)
		if title == "" {
			title = profileName
		}
		body := strings.TrimSpace(inc.Body)
		if body == "" {
			body = strings.TrimSpace(inc.Message)
		}
		created := strings.TrimSpace(inc.CreatedAt)
		if created == "" {
			created = strings.TrimSpace(inc.LegacyTS)
		}
		if created == "" {
			created = nowStr
		}

		item := NotificationItem{
			ID:          id,
			ProfileID:   profileID,
			ProfileName: profileName,
			Origin:      origin,
			Title:       title,
			Body:        body,
			URL:         strings.TrimSpace(inc.URL),
			CreatedAt:   created,
			Read:        false,
		}
		added = append(added, item)
		existing = append(existing, item)
	}

	if len(added) == 0 {
		return nil, nil
	}
	existing = sortAndCapItems(existing)
	if err := s.saveLocked(existing); err != nil {
		return nil, err
	}
	return added, nil
}

func (s *Store) Find(profileID, id string) (NotificationItem, bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	items, err := s.loadLocked()
	if err != nil {
		return NotificationItem{}, false, err
	}
	for _, it := range items {
		if it.ID == id && (profileID == "" || it.ProfileID == profileID) {
			return it, true, nil
		}
	}
	return NotificationItem{}, false, nil
}

func (s *Store) MarkRead(profileID, id string) (bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	items, err := s.loadLocked()
	if err != nil {
		return false, err
	}
	changed := false
	for i := range items {
		if items[i].ID == id && (profileID == "" || items[i].ProfileID == profileID) {
			if !items[i].Read {
				items[i].Read = true
				changed = true
			}
		}
	}
	if !changed {
		return false, nil
	}
	return true, s.saveLocked(items)
}

func (s *Store) MarkAllRead() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	items, err := s.loadLocked()
	if err != nil {
		return err
	}
	changed := false
	for i := range items {
		if !items[i].Read {
			items[i].Read = true
			changed = true
		}
	}
	if !changed {
		return nil
	}
	return s.saveLocked(items)
}

func (s *Store) DeleteProfileItems(profileID string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	items, err := s.loadLocked()
	if err != nil {
		return err
	}
	filtered := make([]NotificationItem, 0, len(items))
	for _, it := range items {
		if it.ProfileID != profileID {
			filtered = append(filtered, it)
		}
	}
	return s.saveLocked(filtered)
}
