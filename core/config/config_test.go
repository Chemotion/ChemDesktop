package config

import (
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"
)

func setTestEnvDirs(t *testing.T, dir string) {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Setenv("APPDATA", dir)
		t.Setenv("USERPROFILE", dir)
	} else {
		t.Setenv("XDG_CONFIG_HOME", dir)
		t.Setenv("HOME", dir)
	}
}

func TestConfigLoadSaveSchemaV1(t *testing.T) {
	tempDir := t.TempDir()
	setTestEnvDirs(t, tempDir)

	cfg := LoadConfig()
	if cfg.SchemaVersion != CurrentSchemaVersion {
		t.Errorf("expected SchemaVersion %d, got %d", CurrentSchemaVersion, cfg.SchemaVersion)
	}

	customPath := filepath.Join(tempDir, "downloads")
	if err := SetDownloadDirectory(customPath); err != nil {
		t.Fatalf("failed to save download directory: %v", err)
	}

	if got := GetDownloadDirectory(); got != customPath {
		t.Errorf("expected path %q, got %q", customPath, got)
	}
}

func TestGetDownloadDirectory(t *testing.T) {
	tempDir := t.TempDir()
	setTestEnvDirs(t, tempDir)

	dir := GetDownloadDirectory()
	if dir == "" {
		t.Error("expected non-empty download directory")
	}
	if _, err := os.Stat(dir); err != nil {
		t.Errorf("download directory was not created: %v", err)
	}
}

func TestEnsureAndCustomDownloadDirectory(t *testing.T) {
	tempDir := t.TempDir()
	setTestEnvDirs(t, tempDir)

	EnsureDownloadDirectory()
	def := GetDownloadDirectory()
	if _, err := os.Stat(def); err != nil {
		t.Errorf("expected default download dir to exist: %v", err)
	}

	custom := filepath.Join(tempDir, "custom-dl")
	if err := SetDownloadDirectory(custom); err != nil {
		t.Fatalf("SetDownloadDirectory: %v", err)
	}
	if got := GetDownloadDirectory(); got != custom {
		t.Errorf("expected custom dir %q, got %q", custom, got)
	}
}

func TestThemeToggle(t *testing.T) {
	tempDir := t.TempDir()
	setTestEnvDirs(t, tempDir)

	if LoadCurrentTheme() {
		t.Error("expected default theme to be light (false)")
	}

	SaveCurrentTheme(true)
	if !LoadCurrentTheme() {
		t.Error("expected theme to be Dark (true)")
	}
	if cfg := LoadConfig(); cfg.Theme != "dark" {
		t.Errorf("expected config.json Theme \"dark\", got %q", cfg.Theme)
	}

	SaveCurrentTheme(false)
	if LoadCurrentTheme() {
		t.Error("expected theme to be Light (false)")
	}
}

func TestGetAppDataDirAlwaysAbsolute(t *testing.T) {
	tempDir := t.TempDir()
	setTestEnvDirs(t, tempDir)

	dir := GetAppDataDir()
	if !filepath.IsAbs(dir) {
		t.Fatalf("expected absolute path with env set, got %q", dir)
	}
	if filepath.Base(dir) != "ChemDesktop" {
		t.Fatalf("expected base dir ChemDesktop, got %q", dir)
	}

	t.Setenv("APPDATA", "")
	t.Setenv("XDG_CONFIG_HOME", "")
	t.Setenv("HOME", "")

	fallbackDir := GetAppDataDir()
	if !filepath.IsAbs(fallbackDir) {
		t.Fatalf("expected absolute fallback path, got %q", fallbackDir)
	}
	if filepath.Base(fallbackDir) != "ChemDesktop" {
		t.Fatalf("expected base dir ChemDesktop on fallback, got %q", fallbackDir)
	}
}

func TestNormalizeExtension(t *testing.T) {
	validCases := []struct {
		input string
		want  string
	}{
		{".docx", ".docx"},
		{"docx", ".docx"},
		{".DOCX", ".docx"},
		{".tar.gz", ".tar.gz"},
	}
	for _, tc := range validCases {
		got, err := NormalizeExtension(tc.input)
		if err != nil {
			t.Errorf("NormalizeExtension(%q) unexpected error: %v", tc.input, err)
			continue
		}
		if got != tc.want {
			t.Errorf("NormalizeExtension(%q) = %q, want %q", tc.input, got, tc.want)
		}
	}

	for _, input := range []string{"", ".", "..", "../exe", ".a/b", ".a b", ".--"} {
		if got, err := NormalizeExtension(input); err == nil {
			t.Errorf("NormalizeExtension(%q) expected error, got %q", input, got)
		}
	}
}

func TestFileHandlerCRUD(t *testing.T) {
	tempDir := t.TempDir()
	setTestEnvDirs(t, tempDir)

	scriptPath := filepath.Join(tempDir, "handler.sh")
	if err := os.WriteFile(scriptPath, []byte("#!/bin/sh\nexit 0\n"), 0755); err != nil {
		t.Fatal(err)
	}
	nonExecPath := filepath.Join(tempDir, "not-exec.txt")
	if err := os.WriteFile(nonExecPath, []byte("plain"), 0644); err != nil {
		t.Fatal(err)
	}
	subDir := filepath.Join(tempDir, "subdir")
	if err := os.MkdirAll(subDir, 0755); err != nil {
		t.Fatal(err)
	}

	if _, _, err := SetFileHandler(".docx", FileHandler{Executable: ""}); err == nil {
		t.Error("expected error for empty executable")
	}
	if _, _, err := SetFileHandler(".docx", FileHandler{Executable: subDir}); err == nil {
		t.Error("expected error for directory path")
	}
	if runtime.GOOS != "windows" {
		if _, _, err := SetFileHandler(".docx", FileHandler{Executable: nonExecPath}); err == nil {
			t.Error("expected error for non-executable file")
		}
	}

	normExt, saved, err := SetFileHandler("docx", FileHandler{
		Executable: scriptPath,
		Args:       []string{"--writer", ""},
	})
	if err != nil {
		t.Fatalf("SetFileHandler failed: %v", err)
	}
	if normExt != ".docx" || len(saved.Args) != 1 || saved.Args[0] != "--writer" {
		t.Fatalf("unexpected SetFileHandler result: ext=%q saved=%+v", normExt, saved)
	}

	if h, ok := GetFileHandlerForPath("report.DOCX"); !ok || h.Executable != scriptPath {
		t.Errorf("unexpected GetFileHandlerForPath result: ok=%v h=%+v", ok, h)
	}
	if err := DeleteFileHandler(".DOCX"); err != nil {
		t.Fatalf("DeleteFileHandler failed: %v", err)
	}
	if _, ok := GetFileHandlerForPath("report.docx"); ok {
		t.Error("expected removed handler to be absent")
	}
}

func TestPortableSettingsExportImport(t *testing.T) {
	exportDir := t.TempDir()
	setTestEnvDirs(t, exportDir)

	scriptPath := filepath.Join(exportDir, "viewer.sh")
	if err := os.WriteFile(scriptPath, []byte("#!/bin/sh\nexit 0\n"), 0755); err != nil {
		t.Fatal(err)
	}

	SaveCurrentTheme(true)
	if err := SetDownloadDirectory(filepath.Join(exportDir, "machine-only-downloads")); err != nil {
		t.Fatal(err)
	}
	if _, _, err := SetFileHandler("MOL", FileHandler{Executable: scriptPath, Args: []string{"--open"}}); err != nil {
		t.Fatal(err)
	}
	if err := SetModuleEnabled("notifications", false); err != nil {
		t.Fatal(err)
	}
	if _, err := SaveNotificationPollInterval(60); err != nil {
		t.Fatal(err)
	}
	if _, err := UpsertNotificationProfile(NotificationProfile{
		ID:     "eln1",
		Name:   "Lab ELN",
		Origin: "https://eln.example.org",
		Cursor: "c42",
	}); err != nil {
		t.Fatal(err)
	}

	exported := ExportPortableSettings()
	if exported.SchemaVersion != CurrentSchemaVersion {
		t.Fatalf("expected SchemaVersion %d, got %d", CurrentSchemaVersion, exported.SchemaVersion)
	}
	rawJSON, err := json.Marshal(exported)
	if err != nil {
		t.Fatal(err)
	}
	s := string(rawJSON)
	if strings.Contains(s, "machine-only-downloads") || strings.Contains(s, "eln.example.org") || strings.Contains(s, "c42") {
		t.Fatalf("exported portable JSON leaked machine path or profile state: %s", s)
	}

	importDir := t.TempDir()
	setTestEnvDirs(t, importDir)

	for _, badVer := range []int{0, 2} {
		if _, err := ImportPortableSettings(PortableSettings{SchemaVersion: badVer, Theme: "dark"}); err == nil {
			t.Errorf("expected error for SchemaVersion %d", badVer)
		}
	}
	if _, err := ImportPortableSettings(PortableSettings{SchemaVersion: CurrentSchemaVersion, Theme: "neon"}); err == nil {
		t.Error("expected error for invalid Theme")
	}

	missingExec := filepath.Join(importDir, "does-not-exist")
	res, err := ImportPortableSettings(PortableSettings{
		SchemaVersion: CurrentSchemaVersion,
		Theme:         "dark",
		Modules: PortableModulesSettings{
			LocalLink: PortableLocalLinkSettings{
				FileHandlers: map[string]FileHandler{
					"mol":  {Executable: scriptPath, Args: []string{"--view", ""}},
					".xyz": {Executable: missingExec},
				},
			},
			Notifications: PortableNotificationsSettings{
				PollIntervalSeconds: 90,
			},
		},
	})
	if err != nil {
		t.Fatalf("ImportPortableSettings failed: %v", err)
	}
	if res.Theme != "dark" || res.PollIntervalSeconds != 90 {
		t.Errorf("unexpected import result: %+v", res)
	}
	if len(res.AppliedHandlers) != 1 || res.AppliedHandlers[0] != ".mol" {
		t.Errorf("expected [.mol], got %v", res.AppliedHandlers)
	}
	if _, skipped := res.SkippedHandlers[".xyz"]; !skipped {
		t.Errorf("expected .xyz skipped, got %v", res.SkippedHandlers)
	}
}

func TestCorruptConfigNotOverwritten(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Unix test")
	}
	tempDir := t.TempDir()
	setTestEnvDirs(t, tempDir)

	cfgPath := GetConfigPath()
	corruptBody := "{corrupt json!!!"
	if err := os.WriteFile(cfgPath, []byte(corruptBody), 0644); err != nil {
		t.Fatal(err)
	}
	scriptPath := filepath.Join(t.TempDir(), "viewer.sh")
	_ = os.WriteFile(scriptPath, []byte("#!/bin/sh\n"), 0755)

	if _, _, err := SetFileHandler(".docx", FileHandler{Executable: scriptPath}); err == nil {
		t.Error("expected error on corrupt config.json")
	}
	SaveCurrentTheme(true)
	_ = GetDownloadDirectory()

	raw, err := os.ReadFile(cfgPath)
	if err != nil || string(raw) != corruptBody {
		t.Fatalf("corrupt config.json was overwritten or unreadable: err=%v raw=%q", err, string(raw))
	}
}

func TestConfigCacheInvalidatesOnDiskChange(t *testing.T) {
	tempDir := t.TempDir()
	setTestEnvDirs(t, tempDir)

	SaveCurrentTheme(false)
	if LoadCurrentTheme() {
		t.Fatal("expected initial theme light")
	}

	cfgPath := GetConfigPath()
	updated := `{"schemaVersion":1,"theme":"dark","modules":{"locallink":{"downloadDirectory":"/tmp/custom-cache-test"}}}`
	if err := os.WriteFile(cfgPath, []byte(updated), 0644); err != nil {
		t.Fatal(err)
	}
	future := time.Now().Add(2 * time.Second)
	_ = os.Chtimes(cfgPath, future, future)

	if !LoadCurrentTheme() {
		t.Error("expected cache invalidation to see dark theme")
	}
	if got := GetDownloadDirectory(); got != "/tmp/custom-cache-test" {
		t.Errorf("expected updated downloadDirectory, got %q", got)
	}
}

func TestConcurrentConfigSafety(t *testing.T) {
	tempDir := t.TempDir()
	setTestEnvDirs(t, tempDir)
	SaveCurrentTheme(true)

	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			_ = GetDownloadDirectory()
			_ = LoadCurrentTheme()
			if idx%2 == 0 {
				SaveCurrentTheme(true)
			}
		}(i)
	}
	wg.Wait()

	if !LoadCurrentTheme() {
		t.Error("expected Theme dark preserved")
	}
}

func TestNotificationProfileCRUDAndTokens(t *testing.T) {
	tempDir := t.TempDir()
	setTestEnvDirs(t, tempDir)

	if _, err := UpsertNotificationProfile(NotificationProfile{
		ID:     "demo_chemotion_net",
		Name:   "Demo ELN",
		Origin: "https://demo.chemotion.net",
		Status: "connected",
	}); err != nil {
		t.Fatalf("UpsertNotificationProfile: %v", err)
	}

	if err := UpdateNotificationProfileState("demo_chemotion_net", "cur-5", `"etag-5"`, "connected", "2026-11-30T10:00:00Z", ""); err != nil {
		t.Fatalf("UpdateNotificationProfileState: %v", err)
	}

	nc := LoadNotificationConfig()
	if len(nc.Profiles) != 1 || nc.Profiles[0].Cursor != "cur-5" || nc.Profiles[0].ETag != `"etag-5"` {
		t.Fatalf("unexpected notification config: %+v", nc)
	}

	store := NewFileTokenStore("")
	if err := store.Set("notifications:demo_chemotion_net", "chemtoken_secret123"); err != nil {
		t.Fatalf("TokenStore.Set: %v", err)
	}
	got, err := store.Get("notifications:demo_chemotion_net")
	if err != nil || got != "chemtoken_secret123" {
		t.Fatalf("TokenStore.Get = %q err=%v", got, err)
	}

	secretsPath := filepath.Join(GetAppDataDir(), "secrets.json")
	info, err := os.Stat(secretsPath)
	if err != nil {
		t.Fatalf("stat secrets.json: %v", err)
	}
	if runtime.GOOS != "windows" && info.Mode().Perm() != 0600 {
		t.Fatalf("expected 0600 on secrets.json, got %v", info.Mode().Perm())
	}

	if err := DeleteNotificationProfile("demo_chemotion_net"); err != nil {
		t.Fatalf("DeleteNotificationProfile: %v", err)
	}
	if len(LoadNotificationConfig().Profiles) != 0 {
		t.Fatal("expected profiles empty after delete")
	}
	if err := store.Delete("notifications:demo_chemotion_net"); err != nil {
		t.Fatal(err)
	}
	if store.Has("notifications:demo_chemotion_net") {
		t.Fatal("expected deleted token to be absent")
	}
}

func TestUpdateAndCustomCACertPersistence(t *testing.T) {
	tempDir := t.TempDir()
	setTestEnvDirs(t, tempDir)

	if err := SaveUpdateState("2126-01-01T00:00:00Z", "0.1.2", "https://github.com/Chemotion/ChemDesktop/releases/tag/v0.1.2"); err != nil {
		t.Fatalf("SaveUpdateState failed: %v", err)
	}
	checkedOn, latest, releaseURL := LoadUpdateState()
	if checkedOn != "2126-01-01T00:00:00Z" || latest != "0.1.2" || releaseURL == "" {
		t.Fatalf("unexpected LoadUpdateState: %q %q %q", checkedOn, latest, releaseURL)
	}

	if !strings.HasSuffix(DefaultCACertPath(), filepath.Join("ChemDesktop", "ca.pem")) {
		t.Fatalf("unexpected DefaultCACertPath: %q", DefaultCACertPath())
	}
	wantCA := filepath.Join(tempDir, "campus-ca.pem")
	if err := SaveCustomCACertPath(wantCA); err != nil {
		t.Fatal(err)
	}
	if got := LoadCustomCACertPath(); got != wantCA {
		t.Fatalf("LoadCustomCACertPath = %q, want %q", got, wantCA)
	}
}

func TestOpenModuleConfigModuleDataDirSharedProfilesAndViper(t *testing.T) {
	tempDir := t.TempDir()
	setTestEnvDirs(t, tempDir)

	// 1. Module data dir creation and path-traversal validation.
	modDir, err := GetModuleDataDir("Assistant")
	if err != nil {
		t.Fatalf("GetModuleDataDir: %v", err)
	}
	if filepath.Base(modDir) != "assistant" {
		t.Fatalf("expected normalized module dir assistant, got %q", modDir)
	}
	if _, err := os.Stat(modDir); err != nil {
		t.Fatalf("expected module data dir to exist: %v", err)
	}
	for _, badID := range []string{"", "../evil", "a/b", "-bad"} {
		if _, err := GetModuleDataDir(badID); err == nil {
			t.Errorf("expected GetModuleDataDir(%q) error", badID)
		}
	}

	// 2. Open per-module config + SetModuleEnabled toggle preservation.
	type assistantCfg struct {
		Model string `json:"model"`
		Port  int    `json:"port"`
	}
	if err := SaveModuleConfig("assistant", assistantCfg{Model: "claude-sonnet", Port: 9001}); err != nil {
		t.Fatalf("SaveModuleConfig: %v", err)
	}
	if !IsModuleEnabled("assistant") {
		t.Fatal("expected assistant enabled by default")
	}
	if err := SetModuleEnabled("assistant", false); err != nil {
		t.Fatalf("SetModuleEnabled: %v", err)
	}
	if IsModuleEnabled("assistant") {
		t.Fatal("expected assistant disabled after toggle")
	}
	// Saving updated module config without Enabled field preserves disabled toggle.
	if err := SaveModuleConfig("assistant", assistantCfg{Model: "gpt-5", Port: 9002}); err != nil {
		t.Fatalf("SaveModuleConfig second save: %v", err)
	}
	if IsModuleEnabled("assistant") {
		t.Fatal("expected disabled state preserved across SaveModuleConfig")
	}
	var gotCfg assistantCfg
	if err := LoadModuleConfig("assistant", &gotCfg); err != nil {
		t.Fatalf("LoadModuleConfig: %v", err)
	}
	if gotCfg.Model != "gpt-5" || gotCfg.Port != 9002 {
		t.Fatalf("unexpected loaded assistant config: %+v", gotCfg)
	}

	// 3. Shared ELNProfile registry isolation and unpair behavior.
	if _, err := UpsertELNProfile(ELNProfile{
		ID:      "eln_assist_only",
		Name:    "Assistant Only ELN",
		Origin:  "https://assist.example.org",
		Modules: []string{"assistant"},
	}); err != nil {
		t.Fatalf("UpsertELNProfile assist-only: %v", err)
	}
	if _, err := UpsertELNProfile(ELNProfile{
		ID:      "eln_shared",
		Name:    "Shared ELN",
		Origin:  "https://shared.example.org",
		Modules: []string{"assistant"},
	}); err != nil {
		t.Fatalf("UpsertELNProfile shared: %v", err)
	}
	if _, err := UpsertNotificationProfile(NotificationProfile{
		ID:     "eln_shared",
		Name:   "Shared ELN",
		Origin: "https://shared.example.org",
		Status: "connected",
	}); err != nil {
		t.Fatalf("UpsertNotificationProfile shared: %v", err)
	}

	// Notifications must see only notification-enrolled profiles, never assistant-only ones.
	nc := LoadNotificationConfig()
	if len(nc.Profiles) != 1 || nc.Profiles[0].ID != "eln_shared" {
		t.Fatalf("expected only eln_shared in LoadNotificationConfig, got %+v", nc.Profiles)
	}

	// Deleting notification registration must keep eln_shared in ELNProfiles because assistant still uses it.
	if err := DeleteNotificationProfile("eln_shared"); err != nil {
		t.Fatalf("DeleteNotificationProfile shared: %v", err)
	}
	if len(LoadNotificationConfig().Profiles) != 0 {
		t.Fatal("expected 0 notification profiles after detach")
	}
	allProfs := LoadELNProfiles()
	if len(allProfs) != 2 {
		t.Fatalf("expected both ELNProfiles retained when assistant still references shared profile, got %+v", allProfs)
	}

	// 4. Runtime Viper reads config.json and CHEMDESKTOP_* overrides cleanly.
	caPath := filepath.Join(tempDir, "inst-ca.pem")
	if err := SaveCustomCACertPath(caPath); err != nil {
		t.Fatal(err)
	}
	t.Setenv("CHEMDESKTOP_NO_TRAY", "true")
	t.Setenv("CHEMDESKTOP_PORT", "49999")

	rv := NewRuntimeViper()
	if rv.GetString("ca-cert") != caPath {
		t.Fatalf("expected Viper ca-cert=%q from config.json, got %q", caPath, rv.GetString("ca-cert"))
	}
	if !rv.GetBool("no-tray") || rv.GetString("port") != "49999" {
		t.Fatalf("expected Viper env overrides applied: no-tray=%v port=%q", rv.GetBool("no-tray"), rv.GetString("port"))
	}
}
