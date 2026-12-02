package core

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"runtime"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Chemotion/ChemDesktop/core/config"
)

func setupUpdateTestEnv(t *testing.T) {
	t.Helper()
	tempDir := t.TempDir()
	if runtime.GOOS == "windows" {
		t.Setenv("APPDATA", tempDir)
		t.Setenv("USERPROFILE", tempDir)
	} else {
		t.Setenv("XDG_CONFIG_HOME", tempDir)
		t.Setenv("HOME", tempDir)
	}
	t.Setenv("CHEMDESKTOP_DISABLE_UPDATE_CHECK", "")

	origURL := githubLatestReleaseURL
	origNow := updateNowFn
	t.Cleanup(func() {
		githubLatestReleaseURL = origURL
		updateNowFn = origNow
	})
}

func TestClassifyVersionUpdate(t *testing.T) {
	cases := []struct {
		current string
		latest  string
		want    string
	}{
		{"0.1.0", "1.0.0", "outdated"},
		{"0.1.0", "v0.2.0", "outdated"},
		{"0.1.0", "0.1.1", "unpatched"},
		{"0.1.0-rc.1", "0.1.0", "unpatched"},
		{"0.1.0", "v0.1.0", "current"},
		{"0.2.0", "0.1.9", "current"},
		{"0.1.2", "0.1.1", "current"},
		{"dev", "0.1.1", "current"},
		{"0.1.0", "not-a-version", "current"},
	}

	for _, tc := range cases {
		if got := classifyVersionUpdate(tc.current, tc.latest); got != tc.want {
			t.Errorf("classifyVersionUpdate(%q, %q) = %q, want %q", tc.current, tc.latest, got, tc.want)
		}
	}
}

func TestUpdateCheckCacheDisableAndReenable(t *testing.T) {
	setupUpdateTestEnv(t)

	var hits atomic.Int32
	var tagToServe atomic.Value
	tagToServe.Store("v0.1.2")

	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		_ = json.NewEncoder(w).Encode(map[string]string{
			"tag_name": tagToServe.Load().(string),
			"html_url": "https://github.com/Chemotion/ChemDesktop/releases/tag/" + tagToServe.Load().(string),
		})
	}))
	defer ts.Close()
	githubLatestReleaseURL = ts.URL

	now := time.Date(2026, 11, 27, 10, 0, 0, 0, time.UTC)
	updateNowFn = func() time.Time { return now }

	info := CheckForUpdates(context.Background(), "0.1.0", false)
	if hits.Load() != 1 || info.Severity != "unpatched" || info.LatestVersion != "0.1.2" {
		t.Fatalf("unexpected info after first check: hits=%d info=%+v", hits.Load(), info)
	}

	now = now.Add(2 * time.Hour)
	info = CheckForUpdates(context.Background(), "0.1.0", false)
	if hits.Load() != 1 || info.Severity != "unpatched" {
		t.Fatalf("expected cached check, hits=%d info=%+v", hits.Load(), info)
	}

	tagToServe.Store("v0.2.0")
	now = now.Add(25 * time.Hour)
	info = CheckForUpdates(context.Background(), "0.1.0", false)
	if hits.Load() != 2 || info.Severity != "outdated" || info.LatestVersion != "0.2.0" {
		t.Fatalf("expected outdated 0.2.0, hits=%d info=%+v", hits.Load(), info)
	}

	disInfo, err := DisableUpdateChecks("0.1.0")
	if err != nil || !disInfo.Disabled || disInfo.Severity != "disabled" {
		t.Fatalf("DisableUpdateChecks unexpected: err=%v info=%+v", err, disInfo)
	}

	checkedOn, _, _ := config.LoadUpdateState()
	until, err := time.Parse(time.RFC3339, checkedOn)
	if err != nil || until.Sub(now) < 99*365*24*time.Hour {
		t.Fatalf("expected ~100-year future timestamp, got %q", checkedOn)
	}

	info = CheckForUpdates(context.Background(), "0.1.0", false)
	if hits.Load() != 2 || !info.Disabled || info.Severity != "disabled" {
		t.Fatalf("expected snoozed check with 0 extra hits, hits=%d info=%+v", hits.Load(), info)
	}

	reInfo, err := EnableUpdateChecks(context.Background(), "0.1.0")
	if err != nil || hits.Load() != 3 || reInfo.Disabled || reInfo.Severity != "outdated" {
		t.Fatalf("expected re-enabled fresh check, err=%v hits=%d info=%+v", err, hits.Load(), reInfo)
	}
}

func TestUpdateEnvDisableAndUntrustedURLFallback(t *testing.T) {
	setupUpdateTestEnv(t)

	var hits atomic.Int32
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		_ = json.NewEncoder(w).Encode(map[string]string{
			"tag_name": "v1.0.0",
			"html_url": "https://evil.example/malware",
		})
	}))
	defer ts.Close()
	githubLatestReleaseURL = ts.URL

	t.Setenv("CHEMDESKTOP_DISABLE_UPDATE_CHECK", "1")
	info := CheckForUpdates(context.Background(), "0.1.0", false)
	if hits.Load() != 0 || !info.Disabled || info.Severity != "disabled" {
		t.Fatalf("expected env disable to skip HTTP check, hits=%d info=%+v", hits.Load(), info)
	}

	info = CheckForUpdates(context.Background(), "0.1.0", true)
	if hits.Load() != 1 || info.Severity != "outdated" || info.ReleaseURL != githubReleasesPageURL {
		t.Fatalf("expected sanitized fallback URL and outdated severity, got hits=%d info=%+v", hits.Load(), info)
	}
}

func TestParseUpdateCLIFlags(t *testing.T) {
	if d, e := ParseUpdateCLIFlags([]string{"--disable-update-check"}); !d || e {
		t.Fatalf("expected (true, false), got (%v, %v)", d, e)
	}
	if d, e := ParseUpdateCLIFlags([]string{"--enable-update-check"}); d || !e {
		t.Fatalf("expected (false, true), got (%v, %v)", d, e)
	}
}
