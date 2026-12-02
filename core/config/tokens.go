package config

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
)

// TokenStore persists module secrets (such as paired chemtoken_ values) outside
// config.json and portable settings exports.
type TokenStore interface {
	Get(key string) (string, error)
	Set(key, value string) error
	Delete(key string) error
	Has(key string) bool
}

// FileTokenStore stores secrets in <AppDataDir>/secrets.json with strict 0600 permissions.
// Pure Go implementation avoids CGO keyring dependencies while keeping secrets isolated.
type FileTokenStore struct {
	mu   sync.Mutex
	path string
}

// NewFileTokenStore creates a FileTokenStore backed by <AppDataDir>/secrets.json (or path if non-empty).
func NewFileTokenStore(path string) *FileTokenStore {
	return &FileTokenStore{path: strings.TrimSpace(path)}
}

func (s *FileTokenStore) resolvedPath() string {
	if s != nil && s.path != "" {
		return s.path
	}
	return filepath.Join(GetAppDataDir(), "secrets.json")
}

func (s *FileTokenStore) loadLocked(p string) (map[string]string, error) {
	data, err := os.ReadFile(p)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return make(map[string]string), nil
		}
		return nil, err
	}
	if len(strings.TrimSpace(string(data))) == 0 {
		return make(map[string]string), nil
	}
	var m map[string]string
	if err := json.Unmarshal(data, &m); err != nil {
		return nil, fmt.Errorf("failed to parse secrets store: %w", err)
	}
	if m == nil {
		m = make(map[string]string)
	}
	return m, nil
}

func (s *FileTokenStore) saveLocked(p string, m map[string]string) error {
	dir := filepath.Dir(p)
	if err := os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	data, err := json.MarshalIndent(m, "", "  ")
	if err != nil {
		return err
	}

	tmp, err := os.CreateTemp(dir, "secrets-*.tmp")
	if err != nil {
		return err
	}
	tmpPath := tmp.Name()
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		_ = os.Remove(tmpPath)
		return err
	}
	if err := tmp.Chmod(0600); err != nil {
		_ = tmp.Close()
		_ = os.Remove(tmpPath)
		return err
	}
	if err := tmp.Close(); err != nil {
		_ = os.Remove(tmpPath)
		return err
	}
	if err := os.Rename(tmpPath, p); err != nil {
		_ = os.Remove(tmpPath)
		return err
	}
	_ = os.Chmod(p, 0600)
	return nil
}

func (s *FileTokenStore) Get(key string) (string, error) {
	key = strings.TrimSpace(key)
	if key == "" {
		return "", errors.New("token key cannot be empty")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	m, err := s.loadLocked(s.resolvedPath())
	if err != nil {
		return "", err
	}
	val, ok := m[key]
	if !ok {
		return "", os.ErrNotExist
	}
	return val, nil
}

func (s *FileTokenStore) Set(key, value string) error {
	key = strings.TrimSpace(key)
	if key == "" {
		return errors.New("token key cannot be empty")
	}
	if strings.TrimSpace(value) == "" {
		return errors.New("token value cannot be empty")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	p := s.resolvedPath()
	m, err := s.loadLocked(p)
	if err != nil {
		return err
	}
	m[key] = value
	return s.saveLocked(p, m)
}

func (s *FileTokenStore) Delete(key string) error {
	key = strings.TrimSpace(key)
	if key == "" {
		return nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	p := s.resolvedPath()
	m, err := s.loadLocked(p)
	if err != nil {
		return err
	}
	if _, ok := m[key]; !ok {
		return nil
	}
	delete(m, key)
	return s.saveLocked(p, m)
}

func (s *FileTokenStore) Has(key string) bool {
	val, err := s.Get(key)
	return err == nil && strings.TrimSpace(val) != ""
}
