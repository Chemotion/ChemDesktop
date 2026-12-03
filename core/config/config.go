package config

import (
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"sync"
	"time"
	"unicode"

	"github.com/spf13/viper"
)

const (
	CurrentSchemaVersion   = 1
	DefaultPollIntervalSec = 45
	MinPollIntervalSec     = 15
	MaxPollIntervalSec     = 600

	// DefaultPort is the loopback HTTP port: "CHEMD" on a phone keypad (C=2, H=4, E=3, M=6, D=3),
	// D for desktop, default and daemon. It sits below 32768 to stay clear of the OS
	// ephemeral port ranges (Linux 32768-60999, Windows/macOS 49152-65535) and of
	// Hyper-V/WSL/Docker port reservations on Windows, which are carved from the dynamic range.
	DefaultPort = "24363"
)

type FileHandler struct {
	Executable string   `json:"executable"`
	Args       []string `json:"args,omitempty"`
}

type LocalLinkConfig struct {
	Enabled           *bool                  `json:"enabled,omitempty"`
	DownloadDirectory string                 `json:"downloadDirectory,omitempty"`
	FileHandlers      map[string]FileHandler `json:"fileHandlers,omitempty"`
}

// ELNProfile represents a shared Chemotion ELN connection usable across modules.
type ELNProfile struct {
	ID     string `json:"id"`
	Name   string `json:"name"`
	Origin string `json:"origin"`
	// Account optionally names the ELN user (e.g. login or e-mail), so several
	// accounts on the same ELN can be paired side by side. Empty means "the"
	// account for Origin, as before accounts existed.
	Account string   `json:"account,omitempty"`
	Modules []string `json:"modules,omitempty"`
}

// NotificationSyncState stores per-ELN polling cursor and status metadata for notifications.
type NotificationSyncState struct {
	Cursor     string `json:"cursor,omitempty"`
	ETag       string `json:"etag,omitempty"`
	Status     string `json:"status,omitempty"` // connected, offline, expired, error
	LastSyncAt string `json:"lastSyncAt,omitempty"`
	LastError  string `json:"lastError,omitempty"`
}

// NotificationProfile is the hydrated view combining a shared ELNProfile with notification sync state.
type NotificationProfile struct {
	ID         string `json:"id"`
	Name       string `json:"name"`
	Origin     string `json:"origin"`
	Account    string `json:"account,omitempty"`
	Cursor     string `json:"cursor,omitempty"`
	ETag       string `json:"etag,omitempty"`
	Status     string `json:"status,omitempty"` // connected, offline, expired, error
	LastSyncAt string `json:"lastSyncAt,omitempty"`
	LastError  string `json:"lastError,omitempty"`
}

type NotificationsConfig struct {
	Enabled             *bool                            `json:"enabled,omitempty"`
	PollIntervalSeconds int                              `json:"pollIntervalSeconds,omitempty"`
	States              map[string]NotificationSyncState `json:"states,omitempty"`
	Profiles            []NotificationProfile            `json:"-"`
}

type UpdateConfig struct {
	CheckedOn          string `json:"checkedOn,omitempty"`
	LatestKnownVersion string `json:"latestKnownVersion,omitempty"`
	LatestReleaseURL   string `json:"latestReleaseURL,omitempty"`
}

type AppConfig struct {
	SchemaVersion    int                        `json:"schemaVersion"`
	Theme            string                     `json:"theme,omitempty"`
	CustomCACertPath string                     `json:"customCACertPath,omitempty"`
	Update           UpdateConfig               `json:"update,omitempty"`
	Profiles         []ELNProfile               `json:"profiles,omitempty"`
	Modules          map[string]json.RawMessage `json:"modules,omitempty"`
}

type PortableLocalLinkSettings struct {
	Enabled      *bool                  `json:"enabled,omitempty"`
	FileHandlers map[string]FileHandler `json:"fileHandlers,omitempty"`
}

type PortableNotificationsSettings struct {
	Enabled             *bool `json:"enabled,omitempty"`
	PollIntervalSeconds int   `json:"pollIntervalSeconds,omitempty"`
}

type PortableModulesSettings struct {
	LocalLink     PortableLocalLinkSettings     `json:"locallink,omitempty"`
	Notifications PortableNotificationsSettings `json:"notifications,omitempty"`
}

// PortableSettings represents non-secret ChemDesktop settings safe for clipboard export/import.
type PortableSettings struct {
	SchemaVersion int                     `json:"schemaVersion"`
	Theme         string                  `json:"theme"`
	Modules       PortableModulesSettings `json:"modules,omitempty"`
}

type SettingsImportResult struct {
	Theme               string            `json:"theme"`
	AppliedHandlers     []string          `json:"appliedHandlers"`
	SkippedHandlers     map[string]string `json:"skippedHandlers,omitempty"`
	PollIntervalSeconds int               `json:"pollIntervalSeconds,omitempty"`
}

var (
	configLock    sync.Mutex
	cachedCfgPath string
	cachedCfg     AppConfig
	cachedValid   bool
	cachedModTime time.Time
	cachedSize    int64
)

// ValidateModuleID validates and normalizes a module identifier to lowercase [a-z0-9][a-z0-9_-]{0,31}.
func ValidateModuleID(moduleID string) (string, error) {
	id := strings.ToLower(strings.TrimSpace(moduleID))
	if id == "" || len(id) > 32 {
		return "", errors.New("module ID must be between 1 and 32 characters")
	}
	for i := 0; i < len(id); i++ {
		c := id[i]
		isLower := c >= 'a' && c <= 'z'
		isDigit := c >= '0' && c <= '9'
		if i == 0 {
			if !isLower && !isDigit {
				return "", fmt.Errorf("invalid module ID %q", moduleID)
			}
			continue
		}
		if !isLower && !isDigit && c != '-' && c != '_' {
			return "", fmt.Errorf("invalid module ID %q", moduleID)
		}
	}
	return id, nil
}

// GetAppDataDir returns the platform-specific ChemDesktop application data directory.
func GetAppDataDir() string {
	baseDir, err := os.UserConfigDir()
	if err != nil || strings.TrimSpace(baseDir) == "" {
		baseDir = os.TempDir()
	}
	dir := filepath.Join(baseDir, "ChemDesktop")
	_ = os.MkdirAll(dir, 0755)
	return dir
}

// GetModuleDataDir validates moduleID and ensures <AppDataDir>/modules/<moduleID> exists.
func GetModuleDataDir(moduleID string) (string, error) {
	id, err := ValidateModuleID(moduleID)
	if err != nil {
		return "", err
	}
	dir := filepath.Join(GetAppDataDir(), "modules", id)
	if err := os.MkdirAll(dir, 0755); err != nil {
		return "", err
	}
	return dir, nil
}

// GetConfigPath returns the path to config.json.
func GetConfigPath() string {
	return filepath.Join(GetAppDataDir(), "config.json")
}

// DefaultCACertPath returns the default optional institutional CA PEM path inside AppDataDir.
func DefaultCACertPath() string {
	return filepath.Join(GetAppDataDir(), "ca.pem")
}

// NewRuntimeViper constructs a read-only Viper instance layered with defaults,
// config.json (if present), and CHEMDESKTOP_* environment variables.
// Config mutations must continue using atomic SaveConfig/SaveModuleConfig helpers.
func NewRuntimeViper() *viper.Viper {
	v := viper.New()
	v.SetEnvPrefix("CHEMDESKTOP")
	v.SetEnvKeyReplacer(strings.NewReplacer(".", "_", "-", "_"))
	v.AutomaticEnv()

	v.SetDefault("port", DefaultPort)
	v.SetDefault("no-tray", false)
	v.SetDefault("no-register", false)
	v.SetDefault("ca-cert", "")
	v.SetDefault("disable-update-check", false)

	cfgPath := GetConfigPath()
	if info, err := os.Stat(cfgPath); err == nil && !info.IsDir() {
		v.SetConfigFile(cfgPath)
		v.SetConfigType("json")
		_ = v.ReadInConfig()
	}
	if customCA := strings.TrimSpace(v.GetString("customCACertPath")); customCA != "" {
		v.SetDefault("ca-cert", customCA)
	}
	return v
}

func cloneBoolPtr(b *bool) *bool {
	if b == nil {
		return nil
	}
	v := *b
	return &v
}

func cloneAppConfig(cfg AppConfig) AppConfig {
	out := cfg
	if cfg.Profiles != nil {
		out.Profiles = make([]ELNProfile, len(cfg.Profiles))
		for i, p := range cfg.Profiles {
			cp := p
			if p.Modules != nil {
				cp.Modules = append([]string(nil), p.Modules...)
			}
			out.Profiles[i] = cp
		}
	}
	if cfg.Modules != nil {
		out.Modules = make(map[string]json.RawMessage, len(cfg.Modules))
		for k, raw := range cfg.Modules {
			if raw != nil {
				cp := make(json.RawMessage, len(raw))
				copy(cp, raw)
				out.Modules[k] = cp
			}
		}
	}
	return out
}

func defaultAppConfig() AppConfig {
	return AppConfig{
		SchemaVersion: CurrentSchemaVersion,
	}
}

func loadConfigLockedStrict() (AppConfig, error) {
	cfgPath := GetConfigPath()
	info, err := os.Stat(cfgPath)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return defaultAppConfig(), nil
		}
		return defaultAppConfig(), err
	}

	if cachedValid && cachedCfgPath == cfgPath && info.Size() == cachedSize && info.ModTime().Equal(cachedModTime) {
		return cloneAppConfig(cachedCfg), nil
	}

	data, err := os.ReadFile(cfgPath)
	if err != nil {
		return defaultAppConfig(), err
	}

	cfg := defaultAppConfig()
	if err := json.Unmarshal(data, &cfg); err != nil {
		return defaultAppConfig(), fmt.Errorf("failed to parse config.json: %w", err)
	}
	if cfg.SchemaVersion == 0 {
		cfg.SchemaVersion = CurrentSchemaVersion
	}

	cachedCfgPath = cfgPath
	cachedCfg = cloneAppConfig(cfg)
	cachedValid = true
	cachedModTime = info.ModTime()
	cachedSize = info.Size()
	return cfg, nil
}

func loadConfigLocked() AppConfig {
	cfg, err := loadConfigLockedStrict()
	if err != nil {
		log.Printf("config: %v", err)
	}
	return cfg
}

// LoadConfig loads the app configuration from config.json.
func LoadConfig() AppConfig {
	configLock.Lock()
	defer configLock.Unlock()
	return loadConfigLocked()
}

func saveConfigLocked(cfg AppConfig) error {
	if cfg.SchemaVersion == 0 {
		cfg.SchemaVersion = CurrentSchemaVersion
	}
	dir := GetAppDataDir()
	if err := os.MkdirAll(dir, 0755); err != nil {
		return err
	}

	data, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return err
	}

	tmpFile, err := os.CreateTemp(dir, "config-*.tmp")
	if err != nil {
		return err
	}
	tmpPath := tmpFile.Name()

	if _, err := tmpFile.Write(data); err != nil {
		_ = tmpFile.Close()
		_ = os.Remove(tmpPath)
		return err
	}
	if err := tmpFile.Close(); err != nil {
		_ = os.Remove(tmpPath)
		return err
	}
	cfgPath := GetConfigPath()
	if err := os.Rename(tmpPath, cfgPath); err != nil {
		_ = os.Remove(tmpPath)
		return err
	}

	if info, statErr := os.Stat(cfgPath); statErr == nil {
		cachedCfgPath = cfgPath
		cachedCfg = cloneAppConfig(cfg)
		cachedValid = true
		cachedModTime = info.ModTime()
		cachedSize = info.Size()
	} else {
		cachedValid = false
	}
	return nil
}

// SaveConfig saves the configuration to config.json.
func SaveConfig(cfg AppConfig) error {
	configLock.Lock()
	defer configLock.Unlock()
	return saveConfigLocked(cfg)
}

func decodeModuleRaw(cfg AppConfig, id string, dst any) error {
	if cfg.Modules == nil {
		return nil
	}
	raw, ok := cfg.Modules[id]
	if !ok || len(raw) == 0 || string(raw) == "null" {
		return nil
	}
	return json.Unmarshal(raw, dst)
}

func preserveEnabledFlag(existing, updated json.RawMessage) json.RawMessage {
	if len(existing) == 0 || len(updated) == 0 {
		return updated
	}
	var existingMap map[string]json.RawMessage
	if err := json.Unmarshal(existing, &existingMap); err != nil {
		return updated
	}
	enabledVal, hasExistingEnabled := existingMap["enabled"]
	if !hasExistingEnabled {
		return updated
	}
	var updatedMap map[string]json.RawMessage
	if err := json.Unmarshal(updated, &updatedMap); err != nil || updatedMap == nil {
		return updated
	}
	if _, hasUpdatedEnabled := updatedMap["enabled"]; hasUpdatedEnabled {
		return updated
	}
	updatedMap["enabled"] = enabledVal
	merged, err := json.Marshal(updatedMap)
	if err != nil {
		return updated
	}
	return json.RawMessage(merged)
}

func encodeModuleRaw(cfg *AppConfig, id string, src any, preserveEnabled bool) error {
	encoded, err := json.Marshal(src)
	if err != nil {
		return err
	}
	raw := json.RawMessage(encoded)
	if cfg.Modules == nil {
		cfg.Modules = make(map[string]json.RawMessage)
	}
	if preserveEnabled {
		raw = preserveEnabledFlag(cfg.Modules[id], raw)
	}
	cfg.Modules[id] = raw
	return nil
}

// LoadModuleConfig decodes the configuration block for moduleID into dst.
// Returns nil without modifying dst when no saved configuration exists for moduleID.
func LoadModuleConfig(moduleID string, dst any) error {
	id, err := ValidateModuleID(moduleID)
	if err != nil {
		return err
	}
	if dst == nil {
		return errors.New("destination pointer cannot be nil")
	}
	configLock.Lock()
	cfg, err := loadConfigLockedStrict()
	configLock.Unlock()
	if err != nil {
		return err
	}
	return decodeModuleRaw(cfg, id, dst)
}

// SaveModuleConfig atomically persists src under cfg.Modules[moduleID].
// If src omits "enabled", any existing "enabled" toggle is preserved.
func SaveModuleConfig(moduleID string, src any) error {
	id, err := ValidateModuleID(moduleID)
	if err != nil {
		return err
	}
	configLock.Lock()
	defer configLock.Unlock()

	cfg, err := loadConfigLockedStrict()
	if err != nil {
		return err
	}
	if err := encodeModuleRaw(&cfg, id, src, true); err != nil {
		return err
	}
	return saveConfigLocked(cfg)
}

// IsModuleEnabled reports whether the named module is enabled (defaults to true).
func IsModuleEnabled(moduleID string) bool {
	return ModuleEnabledOr(moduleID, true)
}

// ModuleEnabledOr reports whether the named module is enabled: the
// modules.<id>.enabled flag in config.json if set, otherwise def.
func ModuleEnabledOr(moduleID string, def bool) bool {
	id, err := ValidateModuleID(moduleID)
	if err != nil {
		return false
	}

	configLock.Lock()
	cfg := loadConfigLocked()
	configLock.Unlock()

	var flag struct {
		Enabled *bool `json:"enabled"`
	}
	if err := decodeModuleRaw(cfg, id, &flag); err == nil && flag.Enabled != nil {
		return *flag.Enabled
	}
	return def
}

// SetModuleEnabled enables or disables any valid module ID in config.json without clobbering sibling keys.
func SetModuleEnabled(moduleID string, enabled bool) error {
	id, err := ValidateModuleID(moduleID)
	if err != nil {
		return err
	}

	configLock.Lock()
	defer configLock.Unlock()

	cfg, err := loadConfigLockedStrict()
	if err != nil {
		return err
	}

	obj := make(map[string]any)
	if cfg.Modules != nil {
		if raw := cfg.Modules[id]; len(raw) > 0 && string(raw) != "null" {
			_ = json.Unmarshal(raw, &obj)
		}
	}
	obj["enabled"] = enabled
	if err := encodeModuleRaw(&cfg, id, obj, false); err != nil {
		return err
	}
	return saveConfigLocked(cfg)
}

func mergeModuleTags(existing, add []string) []string {
	seen := make(map[string]bool, len(existing)+len(add))
	var out []string
	appendTag := func(raw string) {
		id, err := ValidateModuleID(raw)
		if err != nil || seen[id] {
			return
		}
		seen[id] = true
		out = append(out, id)
	}
	for _, t := range existing {
		appendTag(t)
	}
	for _, t := range add {
		appendTag(t)
	}
	return out
}

func removeModuleTag(tags []string, target string) []string {
	if len(tags) == 0 {
		return nil
	}
	out := make([]string, 0, len(tags))
	for _, t := range tags {
		if !strings.EqualFold(strings.TrimSpace(t), target) {
			out = append(out, t)
		}
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

func hasModuleTag(tags []string, target string) bool {
	for _, t := range tags {
		if strings.EqualFold(strings.TrimSpace(t), target) {
			return true
		}
	}
	return false
}

func upsertELNProfileLocked(cfg *AppConfig, profile ELNProfile) (ELNProfile, error) {
	id := strings.TrimSpace(profile.ID)
	origin := strings.TrimSpace(profile.Origin)
	if id == "" || origin == "" {
		return ELNProfile{}, errors.New("profile id and origin are required")
	}

	account := strings.TrimSpace(profile.Account)
	cleanTags := mergeModuleTags(nil, profile.Modules)
	for i := range cfg.Profiles {
		existing := &cfg.Profiles[i]
		// Same ID, or same ELN and same account: two accounts on one ELN are
		// separate profiles.
		sameAccount := strings.EqualFold(strings.TrimSpace(existing.Account), account)
		if existing.ID == id || (strings.EqualFold(existing.Origin, origin) && sameAccount) {
			if name := strings.TrimSpace(profile.Name); name != "" {
				existing.Name = name
			}
			existing.Origin = origin
			existing.Modules = mergeModuleTags(existing.Modules, cleanTags)
			cp := *existing
			cp.Modules = append([]string(nil), existing.Modules...)
			return cp, nil
		}
	}

	inserted := ELNProfile{
		ID:      id,
		Name:    strings.TrimSpace(profile.Name),
		Origin:  origin,
		Account: account,
		Modules: cleanTags,
	}
	cfg.Profiles = append(cfg.Profiles, inserted)
	cp := inserted
	cp.Modules = append([]string(nil), inserted.Modules...)
	return cp, nil
}

// LoadELNProfiles returns a copy of all shared ELN profiles registered in config.json.
func LoadELNProfiles() []ELNProfile {
	configLock.Lock()
	cfg := loadConfigLocked()
	configLock.Unlock()

	if len(cfg.Profiles) == 0 {
		return nil
	}
	out := make([]ELNProfile, len(cfg.Profiles))
	for i, p := range cfg.Profiles {
		cp := p
		if p.Modules != nil {
			cp.Modules = append([]string(nil), p.Modules...)
		}
		out[i] = cp
	}
	return out
}

// UpsertELNProfile registers or updates a shared ELN profile across modules.
func UpsertELNProfile(profile ELNProfile) (ELNProfile, error) {
	configLock.Lock()
	defer configLock.Unlock()

	cfg, err := loadConfigLockedStrict()
	if err != nil {
		return ELNProfile{}, err
	}
	saved, err := upsertELNProfileLocked(&cfg, profile)
	if err != nil {
		return ELNProfile{}, err
	}
	if err := saveConfigLocked(cfg); err != nil {
		return ELNProfile{}, err
	}
	return saved, nil
}

// DeleteELNProfile removes a shared ELN profile by ID.
func DeleteELNProfile(profileID string) error {
	profileID = strings.TrimSpace(profileID)
	if profileID == "" {
		return errors.New("profile id is required")
	}

	configLock.Lock()
	defer configLock.Unlock()

	cfg, err := loadConfigLockedStrict()
	if err != nil {
		return err
	}
	filtered := make([]ELNProfile, 0, len(cfg.Profiles))
	for _, p := range cfg.Profiles {
		if p.ID != profileID {
			filtered = append(filtered, p)
		}
	}
	if len(filtered) == 0 {
		cfg.Profiles = nil
	} else {
		cfg.Profiles = filtered
	}
	return saveConfigLocked(cfg)
}

// LoadUpdateState returns persisted update-check timestamp, latest known version, and release URL.
func LoadUpdateState() (checkedOn, latestVersion, releaseURL string) {
	configLock.Lock()
	cfg := loadConfigLocked()
	configLock.Unlock()

	return strings.TrimSpace(cfg.Update.CheckedOn),
		strings.TrimSpace(cfg.Update.LatestKnownVersion),
		strings.TrimSpace(cfg.Update.LatestReleaseURL)
}

// SaveUpdateState atomically persists update-check metadata without overwriting unrelated or corrupt config.
func SaveUpdateState(checkedOn, latestVersion, releaseURL string) error {
	configLock.Lock()
	defer configLock.Unlock()

	cfg, err := loadConfigLockedStrict()
	if err != nil {
		return err
	}
	cfg.Update.CheckedOn = strings.TrimSpace(checkedOn)
	cfg.Update.LatestKnownVersion = strings.TrimSpace(latestVersion)
	cfg.Update.LatestReleaseURL = strings.TrimSpace(releaseURL)
	return saveConfigLocked(cfg)
}

// LoadCustomCACertPath returns the configured custom CA certificate path (if any).
func LoadCustomCACertPath() string {
	configLock.Lock()
	cfg := loadConfigLocked()
	configLock.Unlock()
	return strings.TrimSpace(cfg.CustomCACertPath)
}

// SaveCustomCACertPath atomically persists an optional custom CA certificate path without
// overwriting unrelated fields or corrupt config.json files.
func SaveCustomCACertPath(certPath string) error {
	configLock.Lock()
	defer configLock.Unlock()

	cfg, err := loadConfigLockedStrict()
	if err != nil {
		return err
	}
	cfg.CustomCACertPath = strings.TrimSpace(certPath)
	return saveConfigLocked(cfg)
}

// NormalizeExtension validates and normalizes a file extension to lowercase with a leading dot.
func NormalizeExtension(ext string) (string, error) {
	ext = strings.ToLower(strings.TrimSpace(ext))
	if ext == "" {
		return "", errors.New("extension cannot be empty")
	}
	if !strings.HasPrefix(ext, ".") {
		ext = "." + ext
	}
	if len(ext) < 2 || len(ext) > 32 {
		return "", errors.New("extension length must be between 2 and 32 characters")
	}
	if strings.Contains(ext, "..") || strings.ContainsAny(ext, `/\`) {
		return "", errors.New("extension contains invalid path characters")
	}

	hasAlnum := false
	for _, r := range ext[1:] {
		if unicode.IsSpace(r) {
			return "", errors.New("extension cannot contain whitespace")
		}
		switch {
		case (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9'):
			hasAlnum = true
		case r == '.' || r == '_' || r == '-':
		default:
			return "", fmt.Errorf("extension contains invalid character %q", r)
		}
	}
	if !hasAlnum {
		return "", errors.New("extension must contain at least one alphanumeric character")
	}
	return ext, nil
}

// ValidateExecutable validates an executable path or command name and resolves it.
// UnquotePath trims whitespace and one pair of matching surrounding quotes,
// as Windows "Copy as path" (Ctrl+Shift+C) adds them.
func UnquotePath(p string) string {
	p = strings.TrimSpace(p)
	if len(p) >= 2 && (p[0] == '"' || p[0] == '\'') && p[len(p)-1] == p[0] {
		p = strings.TrimSpace(p[1 : len(p)-1])
	}
	return p
}

func ValidateExecutable(execPath string) (string, error) {
	execPath = UnquotePath(execPath)
	if execPath == "" {
		return "", errors.New("executable path cannot be empty")
	}
	if strings.ContainsAny(execPath, "\x00\r\n") {
		return "", errors.New("executable path contains invalid control characters")
	}

	if filepath.IsAbs(execPath) || strings.ContainsAny(execPath, `/\`+string(filepath.Separator)) {
		clean := filepath.Clean(execPath)
		info, err := os.Stat(clean)
		if err != nil {
			return "", errors.New("executable path does not exist or is inaccessible")
		}
		if runtime.GOOS == "darwin" && strings.HasSuffix(strings.ToLower(clean), ".app") && info.IsDir() {
			return clean, nil
		}
		if info.IsDir() {
			return "", errors.New("executable path must be a file, not a directory")
		}
		if runtime.GOOS != "windows" && info.Mode()&0111 == 0 {
			return "", errors.New("file is not executable")
		}
		return clean, nil
	}

	resolved, err := exec.LookPath(execPath)
	if err != nil {
		return "", fmt.Errorf("executable %q not found in PATH", execPath)
	}
	return resolved, nil
}

// ValidateArgs validates and cleans command-line arguments for a file handler.
func ValidateArgs(args []string) ([]string, error) {
	var cleaned []string
	for _, arg := range args {
		if strings.ContainsAny(arg, "\x00\r\n") {
			return nil, errors.New("argument contains invalid control characters")
		}
		if strings.TrimSpace(arg) == "" {
			continue
		}
		cleaned = append(cleaned, arg)
	}
	if len(cleaned) == 0 {
		return nil, nil
	}
	return cleaned, nil
}

func cloneFileHandler(h FileHandler) FileHandler {
	var argsCopy []string
	if len(h.Args) > 0 {
		argsCopy = make([]string, len(h.Args))
		copy(argsCopy, h.Args)
	}
	return FileHandler{
		Executable: h.Executable,
		Args:       argsCopy,
	}
}

func cloneHandlersNormalized(raw map[string]FileHandler) map[string]FileHandler {
	handlers := make(map[string]FileHandler)
	for k, h := range raw {
		normKey, err := NormalizeExtension(k)
		if err != nil {
			normKey = strings.ToLower(strings.TrimSpace(k))
		}
		if _, exists := handlers[normKey]; exists && k != normKey {
			continue
		}
		handlers[normKey] = cloneFileHandler(h)
	}
	return handlers
}

func deleteMatchingHandlerKeys(handlers map[string]FileHandler, normExt string) {
	for k := range handlers {
		if norm, err := NormalizeExtension(k); (err == nil && norm == normExt) || strings.EqualFold(k, normExt) {
			delete(handlers, k)
		}
	}
}

func decodeLocalLinkLocked(cfg AppConfig) LocalLinkConfig {
	var ll LocalLinkConfig
	if err := decodeModuleRaw(cfg, "locallink", &ll); err != nil {
		log.Printf("config: decode locallink module failed: %v", err)
	}
	return ll
}

func encodeLocalLinkLocked(cfg *AppConfig, ll LocalLinkConfig) error {
	return encodeModuleRaw(cfg, "locallink", ll, false)
}

// GetFileHandlers returns a copy of all configured file handlers keyed by normalized extension.
func GetFileHandlers() map[string]FileHandler {
	configLock.Lock()
	cfg := loadConfigLocked()
	configLock.Unlock()

	ll := decodeLocalLinkLocked(cfg)
	return cloneHandlersNormalized(ll.FileHandlers)
}

// GetFileHandlerForPath returns the configured file handler for the given file path's extension.
func GetFileHandlerForPath(filePath string) (FileHandler, bool) {
	ext := strings.ToLower(filepath.Ext(filePath))
	if ext == "" {
		return FileHandler{}, false
	}

	handlers := GetFileHandlers()
	h, ok := handlers[ext]
	return h, ok
}

// SetFileHandler validates and stores a custom file handler for the given extension.
func SetFileHandler(ext string, handler FileHandler) (string, FileHandler, error) {
	normExt, err := NormalizeExtension(ext)
	if err != nil {
		return "", FileHandler{}, err
	}
	execPath, err := ValidateExecutable(handler.Executable)
	if err != nil {
		return "", FileHandler{}, err
	}
	args, err := ValidateArgs(handler.Args)
	if err != nil {
		return "", FileHandler{}, err
	}

	validated := FileHandler{
		Executable: execPath,
		Args:       args,
	}

	configLock.Lock()
	defer configLock.Unlock()

	cfg, err := loadConfigLockedStrict()
	if err != nil {
		return "", FileHandler{}, err
	}
	ll := decodeLocalLinkLocked(cfg)
	if ll.FileHandlers == nil {
		ll.FileHandlers = make(map[string]FileHandler)
	}
	deleteMatchingHandlerKeys(ll.FileHandlers, normExt)
	ll.FileHandlers[normExt] = validated

	if err := encodeLocalLinkLocked(&cfg, ll); err != nil {
		return "", FileHandler{}, err
	}
	if err := saveConfigLocked(cfg); err != nil {
		return "", FileHandler{}, err
	}
	return normExt, cloneFileHandler(validated), nil
}

// DeleteFileHandler removes the custom file handler for the given extension.
func DeleteFileHandler(ext string) error {
	normExt, err := NormalizeExtension(ext)
	if err != nil {
		return err
	}

	configLock.Lock()
	defer configLock.Unlock()

	cfg, err := loadConfigLockedStrict()
	if err != nil {
		return err
	}
	ll := decodeLocalLinkLocked(cfg)
	deleteMatchingHandlerKeys(ll.FileHandlers, normExt)
	if err := encodeLocalLinkLocked(&cfg, ll); err != nil {
		return err
	}
	return saveConfigLocked(cfg)
}

// GetDownloadDirectory determines and returns the local downloads directory for locallink.
func GetDownloadDirectory() string {
	configLock.Lock()
	defer configLock.Unlock()

	cfg, loadErr := loadConfigLockedStrict()
	ll := decodeLocalLinkLocked(cfg)
	if loadErr == nil && strings.TrimSpace(ll.DownloadDirectory) != "" {
		_ = os.MkdirAll(ll.DownloadDirectory, 0755)
		return ll.DownloadDirectory
	}

	homeDir, err := os.UserHomeDir()
	if err != nil {
		homeDir = os.Getenv("HOME")
	}

	var defaultDir string
	documentsDir := filepath.Join(homeDir, "Documents")

	if runtime.GOOS == "windows" || runtime.GOOS == "darwin" {
		defaultDir = filepath.Join(documentsDir, "ChemDesktop")
	} else {
		if _, err := os.Stat(documentsDir); err == nil {
			defaultDir = filepath.Join(documentsDir, "ChemDesktop")
		} else {
			defaultDir = filepath.Join(homeDir, "ChemDesktop")
		}
	}

	if loadErr != nil {
		log.Printf("config: skipping save of default downloadDirectory because config.json is unreadable: %v", loadErr)
	} else {
		ll.DownloadDirectory = defaultDir
		if encErr := encodeLocalLinkLocked(&cfg, ll); encErr == nil {
			_ = saveConfigLocked(cfg)
		}
	}

	_ = os.MkdirAll(defaultDir, 0755)
	return defaultDir
}

// SetDownloadDirectory persists a custom download directory for locallink.
func SetDownloadDirectory(dir string) error {
	configLock.Lock()
	defer configLock.Unlock()

	cfg, err := loadConfigLockedStrict()
	if err != nil {
		return err
	}
	ll := decodeLocalLinkLocked(cfg)
	ll.DownloadDirectory = strings.TrimSpace(dir)
	if err := encodeLocalLinkLocked(&cfg, ll); err != nil {
		return err
	}
	return saveConfigLocked(cfg)
}

// EnsureDownloadDirectory verifies that the download directory exists.
func EnsureDownloadDirectory() {
	_ = GetDownloadDirectory()
}

// ClampPollInterval bounds notification polling interval to safe limits.
func ClampPollInterval(sec int) int {
	if sec <= 0 {
		return DefaultPollIntervalSec
	}
	if sec < MinPollIntervalSec {
		return MinPollIntervalSec
	}
	if sec > MaxPollIntervalSec {
		return MaxPollIntervalSec
	}
	return sec
}

func decodeNotificationsLocked(cfg AppConfig) NotificationsConfig {
	var nc NotificationsConfig
	if err := decodeModuleRaw(cfg, "notifications", &nc); err != nil {
		log.Printf("config: decode notifications module failed: %v", err)
	}
	return nc
}

func encodeNotificationsLocked(cfg *AppConfig, nc NotificationsConfig) error {
	return encodeModuleRaw(cfg, "notifications", nc, false)
}

// LoadNotificationConfig returns a defensive copy of the notifications module config
// hydrated from the shared ELNProfile registry and notification sync states.
func LoadNotificationConfig() NotificationsConfig {
	configLock.Lock()
	cfg := loadConfigLocked()
	configLock.Unlock()

	nc := decodeNotificationsLocked(cfg)
	out := NotificationsConfig{
		Enabled:             cloneBoolPtr(nc.Enabled),
		PollIntervalSeconds: ClampPollInterval(nc.PollIntervalSeconds),
	}
	if len(nc.States) > 0 {
		out.States = make(map[string]NotificationSyncState, len(nc.States))
		for k, st := range nc.States {
			out.States[k] = st
		}
	}

	for _, p := range cfg.Profiles {
		st, hasState := nc.States[p.ID]
		if !hasState && !hasModuleTag(p.Modules, "notifications") {
			continue
		}
		out.Profiles = append(out.Profiles, NotificationProfile{
			ID:         p.ID,
			Name:       p.Name,
			Origin:     p.Origin,
			Account:    p.Account,
			Cursor:     st.Cursor,
			ETag:       st.ETag,
			Status:     st.Status,
			LastSyncAt: st.LastSyncAt,
			LastError:  st.LastError,
		})
	}
	return out
}

// SaveNotificationPollInterval updates the polling interval in config.json.
func SaveNotificationPollInterval(sec int) (int, error) {
	clamped := ClampPollInterval(sec)
	configLock.Lock()
	defer configLock.Unlock()

	cfg, err := loadConfigLockedStrict()
	if err != nil {
		return 0, err
	}
	nc := decodeNotificationsLocked(cfg)
	nc.PollIntervalSeconds = clamped
	if err := encodeNotificationsLocked(&cfg, nc); err != nil {
		return 0, err
	}
	if err := saveConfigLocked(cfg); err != nil {
		return 0, err
	}
	return clamped, nil
}

// UpsertNotificationProfile registers/updates a shared ELNProfile (tagged with "notifications")
// and stores its notification sync state under modules.notifications.states.
func UpsertNotificationProfile(profile NotificationProfile) (NotificationProfile, error) {
	if strings.TrimSpace(profile.ID) == "" || strings.TrimSpace(profile.Origin) == "" {
		return NotificationProfile{}, errors.New("profile id and origin are required")
	}

	configLock.Lock()
	defer configLock.Unlock()

	cfg, err := loadConfigLockedStrict()
	if err != nil {
		return NotificationProfile{}, err
	}

	sharedProf, err := upsertELNProfileLocked(&cfg, ELNProfile{
		ID:      profile.ID,
		Name:    profile.Name,
		Origin:  profile.Origin,
		Account: profile.Account,
		Modules: []string{"notifications"},
	})
	if err != nil {
		return NotificationProfile{}, err
	}

	nc := decodeNotificationsLocked(cfg)
	if nc.States == nil {
		nc.States = make(map[string]NotificationSyncState)
	}
	st := nc.States[sharedProf.ID]
	if profile.Cursor != "" {
		st.Cursor = profile.Cursor
	}
	if profile.ETag != "" {
		st.ETag = profile.ETag
	}
	if profile.Status != "" {
		st.Status = profile.Status
	}
	if profile.LastSyncAt != "" {
		st.LastSyncAt = profile.LastSyncAt
	}
	st.LastError = profile.LastError
	nc.States[sharedProf.ID] = st

	if err := encodeNotificationsLocked(&cfg, nc); err != nil {
		return NotificationProfile{}, err
	}
	if err := saveConfigLocked(cfg); err != nil {
		return NotificationProfile{}, err
	}

	return NotificationProfile{
		ID:         sharedProf.ID,
		Name:       sharedProf.Name,
		Origin:     sharedProf.Origin,
		Account:    sharedProf.Account,
		Cursor:     st.Cursor,
		ETag:       st.ETag,
		Status:     st.Status,
		LastSyncAt: st.LastSyncAt,
		LastError:  st.LastError,
	}, nil
}

// UpdateNotificationProfileState updates poll cursor, ETag, status, and error for an existing notification profile.
func UpdateNotificationProfileState(profileID, cursor, etag, status, lastSyncAt, lastError string) error {
	configLock.Lock()
	defer configLock.Unlock()

	cfg, err := loadConfigLockedStrict()
	if err != nil {
		return err
	}

	var matched *ELNProfile
	for i := range cfg.Profiles {
		if cfg.Profiles[i].ID == profileID {
			matched = &cfg.Profiles[i]
			break
		}
	}
	nc := decodeNotificationsLocked(cfg)
	st, hasState := nc.States[profileID]
	if matched == nil || (!hasState && !hasModuleTag(matched.Modules, "notifications")) {
		return os.ErrNotExist
	}

	if nc.States == nil {
		nc.States = make(map[string]NotificationSyncState)
	}
	if cursor != "" {
		st.Cursor = cursor
	}
	st.ETag = etag
	if status != "" {
		st.Status = status
	}
	if lastSyncAt != "" {
		st.LastSyncAt = lastSyncAt
	}
	st.LastError = lastError
	nc.States[profileID] = st

	if err := encodeNotificationsLocked(&cfg, nc); err != nil {
		return err
	}
	return saveConfigLocked(cfg)
}

// DeleteNotificationProfile removes profileID from notification sync state and detaches the
// "notifications" tag from the shared ELNProfile (deleting it if no other modules reference it).
func DeleteNotificationProfile(profileID string) error {
	configLock.Lock()
	defer configLock.Unlock()

	cfg, err := loadConfigLockedStrict()
	if err != nil {
		return err
	}

	nc := decodeNotificationsLocked(cfg)
	if nc.States != nil {
		delete(nc.States, profileID)
		if len(nc.States) == 0 {
			nc.States = nil
		}
		if err := encodeNotificationsLocked(&cfg, nc); err != nil {
			return err
		}
	}

	filtered := make([]ELNProfile, 0, len(cfg.Profiles))
	for _, p := range cfg.Profiles {
		if p.ID != profileID {
			filtered = append(filtered, p)
			continue
		}
		p.Modules = removeModuleTag(p.Modules, "notifications")
		if len(p.Modules) > 0 {
			filtered = append(filtered, p)
		}
	}
	if len(filtered) == 0 {
		cfg.Profiles = nil
	} else {
		cfg.Profiles = filtered
	}
	return saveConfigLocked(cfg)
}

// Theme modes stored in config.json. An unset theme follows the system.
const (
	ThemeDark   = "dark"
	ThemeLight  = "light"
	ThemeSystem = "system"
)

func normalizedThemeString(theme string) string {
	switch strings.ToLower(strings.TrimSpace(theme)) {
	case ThemeDark:
		return ThemeDark
	case ThemeLight:
		return ThemeLight
	default:
		return ThemeSystem
	}
}

// LoadThemeMode returns "dark", "light" or "system" (the default: follow the
// operating system's light or dark setting).
func LoadThemeMode() string {
	configLock.Lock()
	defer configLock.Unlock()
	return normalizedThemeString(loadConfigLocked().Theme)
}

// SaveThemeMode stores "dark", "light" or "system" in config.json.
func SaveThemeMode(mode string) error {
	mode = strings.ToLower(strings.TrimSpace(mode))
	switch mode {
	case ThemeDark, ThemeLight, ThemeSystem:
	default:
		return fmt.Errorf("invalid theme %q", mode)
	}
	configLock.Lock()
	defer configLock.Unlock()
	cfg, err := loadConfigLockedStrict()
	if err != nil {
		return fmt.Errorf("refusing to overwrite unreadable config.json: %w", err)
	}
	cfg.Theme = mode
	return saveConfigLocked(cfg)
}

// SaveCurrentTheme saves the theme choice ("dark"/"light") to config.json.
func SaveCurrentTheme(isDarkMode bool) {
	configLock.Lock()
	defer configLock.Unlock()

	cfg, err := loadConfigLockedStrict()
	if err != nil {
		log.Printf("config: refusing to overwrite corrupt config.json while saving theme: %v", err)
		return
	}
	if isDarkMode {
		cfg.Theme = "dark"
	} else {
		cfg.Theme = "light"
	}
	_ = saveConfigLocked(cfg)
}

// LoadCurrentTheme returns true if the theme in config.json is dark.
func LoadCurrentTheme() bool {
	configLock.Lock()
	defer configLock.Unlock()

	cfg := loadConfigLocked()
	return strings.EqualFold(cfg.Theme, "dark")
}

// ExportPortableSettings exports non-secret settings without machine paths or ELN credentials.
func ExportPortableSettings() PortableSettings {
	configLock.Lock()
	cfg := loadConfigLocked()
	configLock.Unlock()

	ll := decodeLocalLinkLocked(cfg)
	nc := decodeNotificationsLocked(cfg)

	return PortableSettings{
		SchemaVersion: CurrentSchemaVersion,
		Theme:         normalizedThemeString(cfg.Theme),
		Modules: PortableModulesSettings{
			LocalLink: PortableLocalLinkSettings{
				Enabled:      cloneBoolPtr(ll.Enabled),
				FileHandlers: cloneHandlersNormalized(ll.FileHandlers),
			},
			Notifications: PortableNotificationsSettings{
				Enabled:             cloneBoolPtr(nc.Enabled),
				PollIntervalSeconds: ClampPollInterval(nc.PollIntervalSeconds),
			},
		},
	}
}

// ImportPortableSettings validates and applies portable settings to config.json.
func ImportPortableSettings(in PortableSettings) (SettingsImportResult, error) {
	if in.SchemaVersion != CurrentSchemaVersion {
		return SettingsImportResult{}, fmt.Errorf("unsupported settings schema version %d (expected %d)", in.SchemaVersion, CurrentSchemaVersion)
	}

	theme := strings.ToLower(strings.TrimSpace(in.Theme))
	switch theme {
	case "", ThemeDark, ThemeLight, ThemeSystem:
	default:
		return SettingsImportResult{}, fmt.Errorf("invalid theme %q", in.Theme)
	}

	validated := make(map[string]FileHandler)
	skipped := make(map[string]string)

	for ext, h := range in.Modules.LocalLink.FileHandlers {
		normExt, err := NormalizeExtension(ext)
		if err != nil {
			skipped[ext] = err.Error()
			continue
		}
		resolvedExec, err := ValidateExecutable(h.Executable)
		if err != nil {
			skipped[normExt] = err.Error()
			continue
		}
		cleanArgs, err := ValidateArgs(h.Args)
		if err != nil {
			skipped[normExt] = err.Error()
			continue
		}
		validated[normExt] = FileHandler{
			Executable: resolvedExec,
			Args:       cleanArgs,
		}
	}

	configLock.Lock()
	cfg, err := loadConfigLockedStrict()
	if err != nil {
		configLock.Unlock()
		return SettingsImportResult{}, err
	}
	if theme != "" {
		cfg.Theme = theme
	}

	ll := decodeLocalLinkLocked(cfg)
	if in.Modules.LocalLink.Enabled != nil {
		ll.Enabled = cloneBoolPtr(in.Modules.LocalLink.Enabled)
	}
	if len(validated) > 0 {
		if ll.FileHandlers == nil {
			ll.FileHandlers = make(map[string]FileHandler)
		}
		for normExt, h := range validated {
			deleteMatchingHandlerKeys(ll.FileHandlers, normExt)
			ll.FileHandlers[normExt] = h
		}
	}
	if err := encodeLocalLinkLocked(&cfg, ll); err != nil {
		configLock.Unlock()
		return SettingsImportResult{}, err
	}

	nc := decodeNotificationsLocked(cfg)
	if in.Modules.Notifications.Enabled != nil {
		nc.Enabled = cloneBoolPtr(in.Modules.Notifications.Enabled)
	}
	if in.Modules.Notifications.PollIntervalSeconds > 0 {
		nc.PollIntervalSeconds = ClampPollInterval(in.Modules.Notifications.PollIntervalSeconds)
	}
	if err := encodeNotificationsLocked(&cfg, nc); err != nil {
		configLock.Unlock()
		return SettingsImportResult{}, err
	}

	err = saveConfigLocked(cfg)
	finalTheme := normalizedThemeString(cfg.Theme)
	finalPoll := ClampPollInterval(nc.PollIntervalSeconds)
	configLock.Unlock()

	if err != nil {
		return SettingsImportResult{}, err
	}

	applied := make([]string, 0, len(validated))
	for ext := range validated {
		applied = append(applied, ext)
	}
	sort.Strings(applied)

	if len(skipped) == 0 {
		skipped = nil
	}

	return SettingsImportResult{
		Theme:               finalTheme,
		AppliedHandlers:     applied,
		SkippedHandlers:     skipped,
		PollIntervalSeconds: finalPoll,
	}, nil
}
