package core

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/Chemotion/ChemDesktop/core/client"
	"github.com/Chemotion/ChemDesktop/core/config"
)

const (
	updateCheckInterval = 24 * time.Hour
	updateDisableYears  = 100
)

var (
	// Configurable release endpoint (matches repository GitHub Releases API).
	githubLatestReleaseURL = "https://api.github.com/repos/Chemotion/ChemDesktop/releases/latest"
	githubReleasesPageURL  = "https://github.com/Chemotion/ChemDesktop/releases/latest"
	updateNowFn            = time.Now
)

// UpdateInfo describes the current version comparison and update-check policy state.
type UpdateInfo struct {
	CurrentVersion string `json:"currentVersion"`
	LatestVersion  string `json:"latestVersion,omitempty"`
	ReleaseURL     string `json:"releaseUrl,omitempty"`
	Severity       string `json:"severity"` // "current" | "unpatched" | "outdated" | "disabled"
	Disabled       bool   `json:"disabled"`
	CheckedAt      string `json:"checkedAt,omitempty"`
	DisabledUntil  string `json:"disabledUntil,omitempty"`
}

func parseSemver(raw string) (major, minor, patch int, prerelease string, ok bool) {
	s := strings.TrimSpace(raw)
	s = strings.TrimPrefix(s, "v")
	s = strings.TrimPrefix(s, "V")
	if s == "" {
		return 0, 0, 0, "", false
	}

	if idx := strings.IndexByte(s, '+'); idx >= 0 {
		s = s[:idx]
	}
	if idx := strings.IndexByte(s, '-'); idx >= 0 {
		prerelease = strings.TrimSpace(s[idx+1:])
		s = s[:idx]
	}

	parts := strings.Split(s, ".")
	if len(parts) < 2 || len(parts) > 3 {
		return 0, 0, 0, "", false
	}

	nums := make([]int, 3)
	for i, part := range parts {
		if part == "" {
			return 0, 0, 0, "", false
		}
		n, err := strconv.Atoi(part)
		if err != nil || n < 0 {
			return 0, 0, 0, "", false
		}
		nums[i] = n
	}

	return nums[0], nums[1], nums[2], prerelease, true
}

func classifyVersionUpdate(current, latest string) string {
	curMaj, curMin, curPat, curPre, okCur := parseSemver(current)
	latMaj, latMin, latPat, latPre, okLat := parseSemver(latest)
	if !okCur || !okLat {
		return "current"
	}

	if latMaj != curMaj {
		if latMaj > curMaj {
			return "outdated"
		}
		return "current"
	}
	if latMin != curMin {
		if latMin > curMin {
			return "outdated"
		}
		return "current"
	}
	if latPat != curPat {
		if latPat > curPat {
			return "unpatched"
		}
		return "current"
	}
	if curPre != "" && latPre == "" {
		return "unpatched"
	}
	return "current"
}

func sanitizeReleaseURL(raw string) string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return githubReleasesPageURL
	}
	parsed, err := url.Parse(raw)
	if err != nil || parsed.Scheme != "https" || !strings.EqualFold(parsed.Host, "github.com") {
		return githubReleasesPageURL
	}
	return parsed.String()
}

func isEnvUpdateCheckDisabled() bool {
	val := strings.TrimSpace(os.Getenv("CHEMDESKTOP_DISABLE_UPDATE_CHECK"))
	return val == "1" || strings.EqualFold(val, "true")
}

// ParseUpdateCLIFlags inspects CLI arguments for update-check enable/disable switches.
func ParseUpdateCLIFlags(args []string) (disable, enable bool) {
	for _, arg := range args {
		switch strings.TrimSpace(arg) {
		case "--disable-update-check", "-disable-update-check":
			disable = true
		case "--enable-update-check", "-enable-update-check":
			enable = true
		}
	}
	return disable, enable
}

func normalizeVer(v string) string {
	v = strings.TrimSpace(v)
	v = strings.TrimPrefix(v, "v")
	return strings.TrimPrefix(v, "V")
}

func buildUpdateInfo(cur, latest, releaseURL, checkedAt string, disabled bool, disabledUntil string) UpdateInfo {
	normalizedLatest := normalizeVer(latest)
	severity := "current"
	if normalizedLatest != "" {
		severity = classifyVersionUpdate(cur, normalizedLatest)
	}
	if disabled && severity == "current" {
		severity = "disabled"
	}
	var safeURL string
	if normalizedLatest != "" || severity == "outdated" || severity == "unpatched" {
		safeURL = sanitizeReleaseURL(releaseURL)
	}
	return UpdateInfo{
		CurrentVersion: cur,
		LatestVersion:  normalizedLatest,
		ReleaseURL:     safeURL,
		Severity:       severity,
		Disabled:       disabled,
		CheckedAt:      checkedAt,
		DisabledUntil:  disabledUntil,
	}
}

// LoadCachedUpdateInfo reads persisted update-check state without performing network I/O.
func LoadCachedUpdateInfo(currentVersion string) UpdateInfo {
	cur := normalizeVer(currentVersion)
	checkedOn, cachedLatest, cachedURL := config.LoadUpdateState()
	now := updateNowFn().UTC()

	if isEnvUpdateCheckDisabled() {
		return buildUpdateInfo(cur, "", "", "", true, "")
	}

	if checkedOn != "" {
		if t, err := time.Parse(time.RFC3339, checkedOn); err == nil {
			if t.After(now) {
				return buildUpdateInfo(cur, "", "", "", true, t.UTC().Format(time.RFC3339))
			}
			return buildUpdateInfo(cur, cachedLatest, cachedURL, t.UTC().Format(time.RFC3339), false, "")
		}
	}

	return buildUpdateInfo(cur, cachedLatest, cachedURL, "", false, "")
}

func fetchLatestReleaseFromGitHub(ctx context.Context, cur string) (latestTag, releaseURL string, err error) {
	reqCtx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()

	req, err := http.NewRequestWithContext(reqCtx, http.MethodGet, githubLatestReleaseURL, nil)
	if err != nil {
		return "", "", err
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("User-Agent", "ChemDesktop/"+cur)

	resp, err := client.HTTPClient().Do(req)
	if err != nil {
		return "", "", err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
		return "", "", fmt.Errorf("unexpected status %d", resp.StatusCode)
	}

	var payload struct {
		TagName string `json:"tag_name"`
		HTMLURL string `json:"html_url"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&payload); err != nil {
		return "", "", err
	}
	if strings.TrimSpace(payload.TagName) == "" {
		return "", "", fmt.Errorf("empty tag_name in release response")
	}
	return payload.TagName, payload.HTMLURL, nil
}

// CheckForUpdates checks GitHub Releases for a newer ChemDesktop release,
// respecting the 24-hour cache interval and the 100-year future-timestamp disable snooze.
func CheckForUpdates(ctx context.Context, currentVersion string, force bool) UpdateInfo {
	cur := normalizeVer(currentVersion)
	now := updateNowFn().UTC()
	envDisabled := isEnvUpdateCheckDisabled()

	checkedOn, cachedLatest, cachedURL := config.LoadUpdateState()
	var checkedAt time.Time
	var hasCheckedAt bool
	if checkedOn != "" {
		if parsed, err := time.Parse(time.RFC3339, checkedOn); err == nil {
			checkedAt = parsed.UTC()
			hasCheckedAt = true
		}
	}

	snoozed := hasCheckedAt && checkedAt.After(now)
	disabledUntil := ""
	if snoozed {
		disabledUntil = checkedAt.Format(time.RFC3339)
	}

	if envDisabled && !force {
		return buildUpdateInfo(cur, "", "", "", true, "")
	}

	if snoozed && !force {
		return buildUpdateInfo(cur, "", "", "", true, disabledUntil)
	}

	if !force && hasCheckedAt && !snoozed && now.Sub(checkedAt) < updateCheckInterval {
		return buildUpdateInfo(cur, cachedLatest, cachedURL, checkedAt.Format(time.RFC3339), false, "")
	}

	latestTag, rawHTMLURL, err := fetchLatestReleaseFromGitHub(ctx, cur)
	if err != nil {
		log.Printf("update check skipped: %v", err)
		checkedStr := ""
		if hasCheckedAt && !snoozed {
			checkedStr = checkedAt.Format(time.RFC3339)
		}
		latestForFallback := cachedLatest
		urlForFallback := cachedURL
		if snoozed || envDisabled {
			latestForFallback = ""
			urlForFallback = ""
		}
		return buildUpdateInfo(cur, latestForFallback, urlForFallback, checkedStr, snoozed || envDisabled, disabledUntil)
	}

	latest := normalizeVer(latestTag)
	safeURL := sanitizeReleaseURL(rawHTMLURL)
	checkedStr := now.Format(time.RFC3339)

	if !snoozed && !envDisabled {
		if saveErr := config.SaveUpdateState(checkedStr, latest, safeURL); saveErr != nil {
			log.Printf("update state save skipped: %v", saveErr)
		}
	}

	return buildUpdateInfo(cur, latest, safeURL, checkedStr, snoozed || envDisabled, disabledUntil)
}

// DisableUpdateChecks disables automatic update checks for 100 years.
func DisableUpdateChecks(currentVersion string) (UpdateInfo, error) {
	now := updateNowFn().UTC()
	until := now.AddDate(updateDisableYears, 0, 0).Format(time.RFC3339)
	if err := config.SaveUpdateState(until, "", ""); err != nil {
		return UpdateInfo{}, err
	}
	return buildUpdateInfo(normalizeVer(currentVersion), "", "", "", true, until), nil
}

// EnableUpdateChecks clears any disable snooze and checks for updates immediately.
func EnableUpdateChecks(ctx context.Context, currentVersion string) (UpdateInfo, error) {
	if err := config.SaveUpdateState("", "", ""); err != nil {
		return UpdateInfo{}, err
	}
	return CheckForUpdates(ctx, currentVersion, true), nil
}
