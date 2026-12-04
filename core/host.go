package core

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/Chemotion/ChemDesktop/core/client"
	"github.com/Chemotion/ChemDesktop/core/config"
	"github.com/Chemotion/ChemDesktop/core/notify"
	"github.com/spf13/cobra"
)

const (
	DefaultPort       = config.DefaultPort
	maxJSONBodyBytes  = 1 << 20
	statusAutoClear   = 10 * time.Second
	browserLaunchNote = "http:// or https:// URL required"
)

// HostConfig configures a ChemDesktop Host runtime.
type HostConfig struct {
	Version    string
	Port       string
	NoTray     bool
	NoRegister bool
	CACertFlag string
	FrontendFS fs.FS
	AssetsFS   fs.FS
}

// DecodeJSONBody strictly parses a bounded JSON request body.
func DecodeJSONBody(r *http.Request, dst interface{}, disallowUnknown bool) error {
	if r.Body == nil {
		return errors.New("empty body")
	}
	raw, err := io.ReadAll(io.LimitReader(r.Body, maxJSONBodyBytes+1))
	if err != nil {
		return err
	}
	if len(raw) > maxJSONBodyBytes {
		return errors.New("request body too large")
	}

	dec := json.NewDecoder(bytes.NewReader(raw))
	if disallowUnknown {
		dec.DisallowUnknownFields()
	}
	if err := dec.Decode(dst); err != nil {
		return err
	}
	var extra interface{}
	if err := dec.Decode(&extra); err != io.EOF {
		return errors.New("trailing JSON data")
	}
	return nil
}

// ParseCLIArgs extracts protocol deep-link URI, CA cert path, and tray/version flags.
func ParseCLIArgs(args []string) (deepLinkURI string, caCertPath string, noTray bool, showVersion bool) {
	for i := 0; i < len(args); i++ {
		arg := strings.TrimSpace(args[i])
		switch {
		case arg == "--no-tray" || arg == "-no-tray":
			noTray = true
		case arg == "--version" || arg == "-version":
			showVersion = true
		case arg == "--ca-cert" || arg == "-ca-cert":
			if i+1 < len(args) {
				i++
				caCertPath = strings.TrimSpace(args[i])
			}
		case strings.HasPrefix(arg, "--ca-cert="):
			caCertPath = strings.TrimSpace(strings.TrimPrefix(arg, "--ca-cert="))
		case strings.HasPrefix(arg, "-ca-cert="):
			caCertPath = strings.TrimSpace(strings.TrimPrefix(arg, "-ca-cert="))
		case deepLinkURI == "" && strings.HasPrefix(strings.ToLower(arg), "chemotion://"):
			deepLinkURI = arg
		}
	}
	return deepLinkURI, caCertPath, noTray, showVersion
}

// ResolveStartupCACertPath picks custom CA bundle according to precedence:
// --ca-cert CLI flag > CHEMDESKTOP_CA_CERT > config.json > <AppDataDir>/ca.pem.
func ResolveStartupCACertPath(cliFlag, envVal, cfgVal, defaultPath, exeDir, appDataDir string) string {
	chosen := strings.TrimSpace(cliFlag)
	if chosen == "" {
		chosen = strings.TrimSpace(envVal)
	}
	if chosen == "" {
		chosen = strings.TrimSpace(cfgVal)
	}
	if chosen == "" && defaultPath != "" {
		if info, err := os.Stat(defaultPath); err == nil && !info.IsDir() {
			chosen = defaultPath
		}
	}
	if chosen == "" {
		return ""
	}
	return client.ResolveCertPath(chosen, exeDir, appDataDir)
}

// ValidateBrowserURL verifies that rawURL is an http:// or https:// URL with a non-empty host.
func ValidateBrowserURL(rawURL string) (string, error) {
	u, err := url.Parse(strings.TrimSpace(rawURL))
	if err != nil {
		return "", err
	}
	if (!strings.EqualFold(u.Scheme, "http") && !strings.EqualFold(u.Scheme, "https")) || u.Host == "" {
		return "", errors.New(browserLaunchNote)
	}
	return u.String(), nil
}

// OpenBrowserURL launches rawURL in the user's default OS browser after validating scheme and host.
func OpenBrowserURL(rawURL string) error {
	safeURL, err := ValidateBrowserURL(rawURL)
	if err != nil {
		return err
	}
	var cmd *exec.Cmd
	switch runtime.GOOS {
	case "windows":
		cmd = exec.Command("rundll32", "url.dll,FileProtocolHandler", safeURL)
	case "darwin":
		cmd = exec.Command("open", safeURL)
	default:
		cmd = exec.Command("xdg-open", safeURL)
	}
	return cmd.Start()
}

// RouteDeepLink parses a chemotion:// URI into target module ID, action, and query parameters.
// Empty host (chemotion://?url=...) or legacy host "open" (chemotion://open?url=...) maps to locallink/open.
func RouteDeepLink(rawURL string) (moduleID string, action string, query url.Values, err error) {
	u, err := url.Parse(strings.TrimSpace(rawURL))
	if err != nil {
		return "", "", nil, err
	}
	if !strings.EqualFold(u.Scheme, "chemotion") {
		return "", "", nil, fmt.Errorf("unsupported URI scheme %q", u.Scheme)
	}
	host := strings.ToLower(strings.TrimSpace(u.Host))
	act := strings.TrimPrefix(strings.ToLower(strings.TrimSpace(u.Path)), "/")
	if host == "" || host == "open" {
		return "locallink", "open", u.Query(), nil
	}
	return host, act, u.Query(), nil
}

// ForwardToRunningInstance checks whether a ChemDesktop instance is already listening
// on 127.0.0.1:<port>, forwards any deep-link URI to POST /api/core/deeplink, and opens
// the running dashboard in the browser. Returns true if an instance was reached.
func ForwardToRunningInstance(port string, deepLinkURI string) bool {
	if strings.TrimSpace(port) == "" {
		port = DefaultPort
	}
	addr := "127.0.0.1:" + port
	conn, err := net.DialTimeout("tcp", addr, 250*time.Millisecond)
	if err != nil {
		return false
	}
	_ = conn.Close()

	pairingToken, tokErr := ReadSessionTokenFile("")

	if strings.TrimSpace(deepLinkURI) != "" {
		payload, _ := json.Marshal(map[string]string{"url": deepLinkURI})
		apiURL := fmt.Sprintf("http://%s/api/core/deeplink", addr)
		fwdClient := &http.Client{Timeout: 5 * time.Second}
		if req, reqErr := http.NewRequest(http.MethodPost, apiURL, bytes.NewReader(payload)); reqErr == nil {
			req.Header.Set("Content-Type", "application/json")
			req.Header.Set("X-Requested-With", "ChemDesktop")
			if tokErr == nil && pairingToken != "" {
				req.Header.Set("Authorization", "Bearer "+pairingToken)
			}
			if resp, postErr := fwdClient.Do(req); postErr == nil {
				_ = resp.Body.Close()
			}
		}
	}

	dashURL := "http://" + addr
	if tokErr == nil && pairingToken != "" {
		dashURL += "/?token=" + pairingToken
	}
	_ = OpenBrowserURL(dashURL)
	return true
}

// Host owns the HTTP server, session auth, system tray, updates, and module lifecycle.
type Host struct {
	cfg     HostConfig
	baseURL string
	tokens  config.TokenStore
	tray    *trayManager
	auth    *SessionAuth

	mu          sync.RWMutex
	modules     map[string]Module
	moduleOrder []string
	enabled     map[string]bool

	stateMu         sync.Mutex
	statusText      string
	progressPct     float64
	progressText    string
	isProcessing    bool
	revision        int64
	statusSeq       uint64
	statusUpdatedAt time.Time
	updateInfo      UpdateInfo
	attention       map[string]string // SetAttention texts by key
}

// NewHost constructs a ChemDesktop Host runtime.
func NewHost(cfg HostConfig) *Host {
	if strings.TrimSpace(cfg.Port) == "" {
		cfg.Port = DefaultPort
	}
	if strings.TrimSpace(cfg.Version) == "" {
		cfg.Version = "0.2.0"
	}
	return &Host{
		cfg:      cfg,
		baseURL:  "http://127.0.0.1:" + cfg.Port,
		tokens:   config.NewFileTokenStore(""),
		tray:     newTrayManager(),
		modules:  make(map[string]Module),
		enabled:  make(map[string]bool),
		revision: 1,
		updateInfo: UpdateInfo{
			CurrentVersion: normalizeVer(cfg.Version),
			Severity:       "current",
		},
	}
}

func (h *Host) applyRuntimeOptions(noTray, noRegister bool, caCertFlag, port string) {
	h.cfg.NoTray = noTray
	h.cfg.NoRegister = noRegister
	if strings.TrimSpace(caCertFlag) != "" {
		h.cfg.CACertFlag = strings.TrimSpace(caCertFlag)
	}
	if strings.TrimSpace(port) != "" {
		h.cfg.Port = strings.TrimSpace(port)
		h.baseURL = "http://127.0.0.1:" + h.cfg.Port
	}
}

// Context returns the HostContext view passed into modules.
func (h *Host) Context() HostContext {
	return h
}

func (h *Host) AppVersion() string {
	return h.cfg.Version
}

func (h *Host) BaseURL() string {
	return h.baseURL
}

func (h *Host) AppDataDir() string {
	return config.GetAppDataDir()
}

func (h *Host) ModuleDataDir(moduleID string) string {
	dir, err := config.GetModuleDataDir(moduleID)
	if err != nil {
		log.Printf("host: invalid module data dir %q: %v", moduleID, err)
		return ""
	}
	return dir
}

func (h *Host) Tokens() config.TokenStore {
	return h.tokens
}

func (h *Host) HTTPClient() *http.Client {
	return client.HTTPClient()
}

func (h *Host) ClientInfo() string {
	return "ChemDesktop/" + normalizeVer(h.cfg.Version)
}

func (h *Host) RedactError(err error, secrets ...string) error {
	return client.RedactError(err, secrets...)
}

func (h *Host) Notify(title, message string) {
	notify.ShowNotification(title, message)
}

func (h *Host) SetStatus(statusText string, progressPct float64, progressText string, isProcessing bool) {
	h.stateMu.Lock()
	h.statusText = statusText
	h.progressPct = progressPct
	h.progressText = progressText
	h.isProcessing = isProcessing
	h.statusUpdatedAt = time.Now()
	h.statusSeq++
	tooltip, alert := h.trayLookLocked()
	h.stateMu.Unlock()
	h.tray.SetLook(tooltip, alert)
}

func (h *Host) SetAttention(key, text string) {
	text = strings.TrimSpace(text)
	h.stateMu.Lock()
	if text == "" {
		delete(h.attention, key)
	} else {
		if h.attention == nil {
			h.attention = make(map[string]string)
		}
		h.attention[key] = text
	}
	tooltip, alert := h.trayLookLocked()
	h.stateMu.Unlock()
	h.tray.SetLook(tooltip, alert)
}

// trayTooltipMax keeps the tooltip inside the Windows limit (127 UTF-16 units).
const trayTooltipMax = 120

// trayLookLocked builds the tray tooltip (the running task, then every attention
// text, sorted by key) and reports whether the icon should show the alert dot.
func (h *Host) trayLookLocked() (string, bool) {
	lines := []string{"ChemDesktop"}
	if h.isProcessing && strings.TrimSpace(h.statusText) != "" {
		line := strings.TrimSpace(h.statusText)
		if h.progressPct > 0 && h.progressPct < 100 {
			line += fmt.Sprintf(" (%.0f%%)", h.progressPct)
		}
		lines = append(lines, line)
	}
	keys := make([]string, 0, len(h.attention))
	for k := range h.attention {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		lines = append(lines, h.attention[k])
	}
	tip := []rune(strings.Join(lines, "\n"))
	if len(tip) > trayTooltipMax {
		tip = append(tip[:trayTooltipMax-1], '…')
	}
	return string(tip), len(keys) > 0
}

func (h *Host) MarkUpdated() {
	h.stateMu.Lock()
	h.revision++
	h.stateMu.Unlock()
}

func (h *Host) autoClearLocked(now time.Time) {
	if !h.isProcessing && h.statusText != "" && !h.statusUpdatedAt.IsZero() &&
		now.Sub(h.statusUpdatedAt) >= statusAutoClear {
		h.statusText = ""
		h.progressText = ""
		h.progressPct = 0
	}
}

func (h *Host) StatusSnapshot() StatusSnapshot {
	h.stateMu.Lock()
	defer h.stateMu.Unlock()
	h.autoClearLocked(time.Now())
	upd := h.updateInfo
	if upd.CurrentVersion == "" {
		upd.CurrentVersion = normalizeVer(h.cfg.Version)
	}
	if upd.Severity == "" {
		upd.Severity = "current"
	}
	return StatusSnapshot{
		StatusText:   h.statusText,
		ProgressPct:  h.progressPct,
		ProgressText: h.progressText,
		IsProcessing: h.isProcessing,
		Revision:     h.revision,
		StatusSeq:    h.statusSeq,
		AppVersion:   h.cfg.Version,
		Update:       upd,
	}
}

func (h *Host) setUpdateInfo(info UpdateInfo) {
	h.stateMu.Lock()
	h.updateInfo = info
	h.stateMu.Unlock()
}

func (h *Host) OpenBrowserURL(rawURL string) error {
	return OpenBrowserURL(rawURL)
}

// OpenModuleTab opens the authenticated ChemDesktop dashboard directly on a module tab hash.
func (h *Host) OpenModuleTab(moduleID string) error {
	id, err := config.ValidateModuleID(moduleID)
	if err != nil {
		return err
	}
	return OpenBrowserURL(h.auth.DashboardURL(h.baseURL) + "#" + id)
}

// ModuleCommands collects CLI subcommands exposed by active SubcommandModules.
func (h *Host) ModuleCommands() []*cobra.Command {
	var cmds []*cobra.Command
	for _, mod := range h.activeModules() {
		if sm, ok := mod.(SubcommandModule); ok {
			for _, cmd := range sm.Commands() {
				if cmd != nil {
					cmds = append(cmds, cmd)
				}
			}
		}
	}
	return cmds
}

// RegisterModule registers a compile-time module with the host.
func (h *Host) RegisterModule(mod Module) error {
	if mod == nil {
		return errors.New("cannot register nil module")
	}
	meta := mod.Meta()
	id := strings.ToLower(strings.TrimSpace(meta.ID))
	if id == "" {
		return errors.New("module ID cannot be empty")
	}

	h.mu.Lock()
	defer h.mu.Unlock()
	if _, exists := h.modules[id]; exists {
		return fmt.Errorf("duplicate module %q", id)
	}
	h.modules[id] = mod
	h.moduleOrder = append(h.moduleOrder, id)
	h.enabled[id] = config.ModuleEnabledOr(id, moduleEnabledByDefault(mod))
	return nil
}

func (h *Host) activeModules() []Module {
	h.mu.RLock()
	defer h.mu.RUnlock()
	out := make([]Module, 0, len(h.moduleOrder))
	for _, id := range h.moduleOrder {
		if h.enabled[id] {
			out = append(out, h.modules[id])
		}
	}
	return out
}

func (h *Host) ModuleMetas() []ModuleMeta {
	h.mu.RLock()
	defer h.mu.RUnlock()
	out := make([]ModuleMeta, 0, len(h.moduleOrder))
	for _, id := range h.moduleOrder {
		meta := h.modules[id].Meta()
		meta.Enabled = h.enabled[id]
		out = append(out, meta)
	}
	return out
}

// HandleDeepLink dispatches a chemotion:// URI to the matching enabled module.
func (h *Host) HandleDeepLink(ctx context.Context, rawURL string) error {
	modID, action, query, err := RouteDeepLink(rawURL)
	if err != nil {
		redacted := client.RedactError(err)
		log.Printf("deeplink parse rejected: %v", redacted)
		return redacted
	}

	h.mu.RLock()
	mod, ok := h.modules[modID]
	isEnabled := h.enabled[modID]
	h.mu.RUnlock()

	if !ok {
		return fmt.Errorf("unknown module %q for deep link", modID)
	}
	if !isEnabled {
		return fmt.Errorf("module %q is disabled", modID)
	}

	if err := mod.HandleDeepLink(ctx, action, query, rawURL); err != nil {
		redacted := client.RedactError(err)
		log.Printf("deeplink %s/%s failed: %v", modID, action, redacted)
		return redacted
	}
	return nil
}

// WithCSRFGuard enforces security headers, allowed methods, loopback Host header validation,
// and Origin verification on state-changing requests.
func WithCSRFGuard(port string, next http.Handler) http.Handler {
	if strings.TrimSpace(port) == "" {
		port = DefaultPort
	}
	allowedOrigins := map[string]bool{
		"http://127.0.0.1:" + port: true,
		"http://localhost:" + port: true,
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hdr := w.Header()
		hdr.Set("X-Content-Type-Options", "nosniff")
		hdr.Set("X-Frame-Options", "DENY")
		hdr.Set("Referrer-Policy", "no-referrer")
		hdr.Set("Permissions-Policy", "camera=(), microphone=(), geolocation=()")
		hdr.Set("Content-Security-Policy", "default-src 'self'; script-src 'self'; style-src 'self' https://fonts.googleapis.com; font-src 'self' https://fonts.gstatic.com; img-src 'self' data:; object-src 'none'; frame-ancestors 'none'")
		if strings.HasPrefix(r.URL.Path, "/api/") {
			hdr.Set("Cache-Control", "no-store")
		}

		switch r.Method {
		case http.MethodGet, http.MethodHead, http.MethodPost, http.MethodPut, http.MethodPatch, http.MethodDelete:
		default:
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}

		if r.Host != "" && r.Host != "127.0.0.1:"+port && !strings.EqualFold(r.Host, "localhost:"+port) {
			http.Error(w, "forbidden host", http.StatusForbidden)
			return
		}

		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			if origin := r.Header.Get("Origin"); origin != "" && !allowedOrigins[strings.ToLower(origin)] {
				http.Error(w, "cross-origin request forbidden", http.StatusForbidden)
				return
			}
			if strings.HasPrefix(r.URL.Path, "/api/") {
				hasCustomHdr := strings.EqualFold(strings.TrimSpace(r.Header.Get("X-Requested-With")), "ChemDesktop")
				hasBearer := strings.HasPrefix(strings.ToLower(strings.TrimSpace(r.Header.Get("Authorization"))), "bearer ")
				if !hasCustomHdr && !hasBearer {
					http.Error(w, "missing required CSRF request header", http.StatusForbidden)
					return
				}
			}
		}
		next.ServeHTTP(w, r)
	})
}

// BuildMux constructs the full HTTP mux for core routes, enabled module routes, and embedded static assets.
func (h *Host) BuildMux(appCtx context.Context) (*http.ServeMux, error) {
	mux := http.NewServeMux()
	if h.auth != nil {
		h.auth.RegisterRoutes(mux)
	}

	mux.HandleFunc("/api/core/status", h.handleCoreStatus)
	mux.HandleFunc("/api/core/theme", h.handleCoreTheme)
	mux.HandleFunc("/api/core/modules", h.handleCoreModules)
	mux.HandleFunc("/api/core/update/check", h.handleCoreUpdateCheck)
	mux.HandleFunc("/api/core/update/settings", h.handleCoreUpdateSettings)
	mux.HandleFunc("/api/core/settings/export", h.handleCoreSettingsExport)
	mux.HandleFunc("/api/core/settings/import", h.handleCoreSettingsImport)
	mux.HandleFunc("/api/core/deeplink", func(w http.ResponseWriter, r *http.Request) {
		h.handleCoreDeepLink(appCtx, w, r)
	})

	wrap := func(fn http.HandlerFunc) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			defer func() {
				if rec := recover(); rec != nil {
					log.Printf("panic in module handler %s %s: %v", r.Method, r.URL.Path, rec)
					http.Error(w, "Internal server error", http.StatusInternalServerError)
				}
			}()
			fn(w, r)
		}
	}
	for _, mod := range h.activeModules() {
		mod.RegisterRoutes(mux, wrap)
		if uiMod, ok := mod.(UIModule); ok {
			id, idErr := config.ValidateModuleID(mod.Meta().ID)
			if idErr != nil {
				return nil, fmt.Errorf("invalid UI module ID %q: %w", mod.Meta().ID, idErr)
			}
			modFS, fsErr := uiMod.FrontendFS()
			if fsErr != nil {
				return nil, fmt.Errorf("resolve frontend assets for module %q: %w", id, fsErr)
			}
			if modFS != nil {
				prefix := "/modules/" + id + "/"
				mux.Handle(prefix, http.StripPrefix(prefix, http.FileServer(http.FS(modFS))))
			}
		}
	}

	if h.cfg.FrontendFS != nil {
		subFS, err := fs.Sub(h.cfg.FrontendFS, "frontend")
		if err != nil {
			return nil, fmt.Errorf("resolve embedded frontend: %w", err)
		}
		mux.Handle("/", http.FileServer(http.FS(subFS)))
	}
	if h.cfg.AssetsFS != nil {
		assetsSubFS, err := fs.Sub(h.cfg.AssetsFS, "assets")
		if err != nil {
			return nil, fmt.Errorf("resolve embedded assets: %w", err)
		}
		mux.Handle("/assets/", http.StripPrefix("/assets/", http.FileServer(http.FS(assetsSubFS))))
	}

	return mux, nil
}

func (h *Host) handleCoreStatus(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}
	snap := h.StatusSnapshot()
	resp := map[string]interface{}{
		"appName":      "ChemDesktop",
		"version":      snap.AppVersion,
		"appVersion":   snap.AppVersion,
		"theme":        config.LoadCurrentTheme(),
		"themeMode":    config.LoadThemeMode(),
		"statusText":   snap.StatusText,
		"progressPct":  snap.ProgressPct,
		"progressText": snap.ProgressText,
		"isProcessing": snap.IsProcessing,
		"revision":     snap.Revision,
		"statusSeq":    snap.StatusSeq,
		"update":       snap.Update,
		"modules":      h.ModuleMetas(),
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(resp)
}

func (h *Host) handleCoreTheme(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodGet:
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"isDark": config.LoadCurrentTheme(), "mode": config.LoadThemeMode()})
	case http.MethodPost:
		// {"mode": "dark"|"light"|"system"}; the older {"isDark": bool} still works.
		var body struct {
			IsDark *bool  `json:"isDark"`
			Mode   string `json:"mode"`
		}
		if err := DecodeJSONBody(r, &body, false); err != nil {
			http.Error(w, "Bad request", http.StatusBadRequest)
			return
		}
		mode := body.Mode
		if mode == "" && body.IsDark != nil {
			mode = map[bool]string{true: config.ThemeDark, false: config.ThemeLight}[*body.IsDark]
		}
		if err := config.SaveThemeMode(mode); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		w.WriteHeader(http.StatusOK)
	default:
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
	}
}

func (h *Host) handleCoreModules(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]interface{}{
		"modules": h.ModuleMetas(),
	})
}

func (h *Host) handleCoreUpdateCheck(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}
	info := CheckForUpdates(r.Context(), h.cfg.Version, true)
	h.setUpdateInfo(info)
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(info)
}

func (h *Host) handleCoreUpdateSettings(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}
	var body struct {
		Disabled bool `json:"disabled"`
	}
	if err := DecodeJSONBody(r, &body, true); err != nil {
		http.Error(w, "Bad request", http.StatusBadRequest)
		return
	}
	var (
		info UpdateInfo
		err  error
	)
	if body.Disabled {
		info, err = DisableUpdateChecks(h.cfg.Version)
	} else {
		info, err = EnableUpdateChecks(r.Context(), h.cfg.Version)
	}
	if err != nil {
		log.Printf("update settings failed: %v", err)
		http.Error(w, "Failed to update check settings", http.StatusInternalServerError)
		return
	}
	h.setUpdateInfo(info)
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(info)
}

func (h *Host) handleCoreSettingsExport(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(config.ExportPortableSettings())
}

func (h *Host) handleCoreSettingsImport(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}
	var payload config.PortableSettings
	if err := DecodeJSONBody(r, &payload, true); err != nil {
		http.Error(w, "Invalid settings JSON", http.StatusBadRequest)
		return
	}
	res, err := config.ImportPortableSettings(payload)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}

	var statusMsg string
	if len(res.SkippedHandlers) > 0 {
		skippedKeys := make([]string, 0, len(res.SkippedHandlers))
		for ext := range res.SkippedHandlers {
			skippedKeys = append(skippedKeys, ext)
		}
		sort.Strings(skippedKeys)
		statusMsg = fmt.Sprintf("Settings imported (%d applied, %d skipped: %s)", len(res.AppliedHandlers), len(skippedKeys), strings.Join(skippedKeys, ", "))
	} else {
		statusMsg = fmt.Sprintf("Settings imported (%d handler(s) applied)", len(res.AppliedHandlers))
	}
	h.SetStatus(statusMsg, 100, "", false)

	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(res)
}

func (h *Host) handleCoreDeepLink(appCtx context.Context, w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}
	var body struct {
		URL string `json:"url"`
	}
	if err := DecodeJSONBody(r, &body, true); err != nil || strings.TrimSpace(body.URL) == "" {
		http.Error(w, "Invalid deep link payload", http.StatusBadRequest)
		return
	}
	if err := h.HandleDeepLink(appCtx, body.URL); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]bool{"ok": true})
}

// Run starts logging, TLS configuration, HTTP server, modules, updates, and optional system tray.
func (h *Host) Run(ctx context.Context, initialDeepLink string) int {
	logCloser, logErr := InitLogging()
	if logErr != nil {
		fmt.Printf("Warning: failed to initialize persistent log file: %v\n", logErr)
	}

	if !h.cfg.NoRegister {
		if regSt, regErr := EnsureProtocolRegistered("", false); regErr != nil {
			log.Printf("protocol registration warning: %v", regErr)
		} else if regSt.Action == "registered" || regSt.Action == "skipped_existing_other" {
			log.Printf("protocol %s://: %s (%s)", regSt.Scheme, regSt.Action, regSt.Message)
		}
	}

	h.setUpdateInfo(LoadCachedUpdateInfo(h.cfg.Version))

	exeDir := ""
	if exePath, exeErr := os.Executable(); exeErr == nil {
		exeDir = filepath.Dir(exePath)
	}
	caPath := ResolveStartupCACertPath(
		h.cfg.CACertFlag,
		os.Getenv("CHEMDESKTOP_CA_CERT"),
		config.LoadCustomCACertPath(),
		config.DefaultCACertPath(),
		exeDir,
		config.GetAppDataDir(),
	)
	for _, warn := range client.ConfigureTLS(caPath) {
		log.Printf("tls warning: %s", warn)
	}
	if caPath != "" {
		log.Printf("Loaded custom CA certificate bundle: %s", caPath)
	}

	ln, err := net.Listen("tcp", "127.0.0.1:"+h.cfg.Port)
	if err != nil {
		log.Printf("Failed to bind 127.0.0.1:%s: %v", h.cfg.Port, err)
		if logCloser != nil {
			_ = logCloser.Close()
		}
		return 1
	}

	auth, err := NewSessionAuth("")
	if err != nil {
		log.Printf("Failed to initialize session auth: %v", err)
		_ = ln.Close()
		if logCloser != nil {
			_ = logCloser.Close()
		}
		return 1
	}
	h.auth = auth

	runCtx, cancel := context.WithCancel(ctx)
	defer cancel()

	mux, err := h.BuildMux(runCtx)
	if err != nil {
		log.Printf("Failed to build router: %v", err)
		auth.Cleanup()
		_ = ln.Close()
		if logCloser != nil {
			_ = logCloser.Close()
		}
		return 1
	}

	server := &http.Server{
		Addr:              "127.0.0.1:" + h.cfg.Port,
		Handler:           WithCSRFGuard(h.cfg.Port, auth.Middleware(mux)),
		ReadHeaderTimeout: 10 * time.Second,
	}

	var wg sync.WaitGroup

	// Start active modules.
	for _, mod := range h.activeModules() {
		if startErr := mod.Start(runCtx); startErr != nil {
			log.Printf("Module %s failed to start: %v", mod.Meta().ID, startErr)
		}
	}

	// Periodic passive GitHub Releases update check.
	wg.Add(1)
	go func() {
		defer wg.Done()
		h.setUpdateInfo(CheckForUpdates(runCtx, h.cfg.Version, false))
		ticker := time.NewTicker(updateCheckInterval)
		defer ticker.Stop()
		for {
			select {
			case <-runCtx.Done():
				return
			case <-ticker.C:
				h.setUpdateInfo(CheckForUpdates(runCtx, h.cfg.Version, false))
			}
		}
	}()

	// HTTP server loop.
	wg.Add(1)
	go func() {
		defer wg.Done()
		if serveErr := server.Serve(ln); serveErr != nil && serveErr != http.ErrServerClosed {
			log.Printf("Server failed: %v", serveErr)
			cancel()
		}
	}()

	// Graceful HTTP shutdown watcher.
	wg.Add(1)
	go func() {
		defer wg.Done()
		<-runCtx.Done()
		log.Println("Shutting down ChemDesktop gracefully...")
		shutdownCtx, shutdownCancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer shutdownCancel()
		_ = server.Shutdown(shutdownCtx)
	}()

	log.Printf("ChemDesktop %s is running at %s", h.cfg.Version, h.baseURL)
	// Console only, never the log file: the token is for typing into the login
	// screen (e.g. after reopening a tab), and log files end up in bug reports.
	fmt.Fprintf(os.Stderr, "Access token for the login screen: %s (also saved in %s)\n", h.auth.PairingToken(), h.auth.tokenFile)

	go func() {
		_ = OpenBrowserURL(h.auth.DashboardURL(h.baseURL))
		if strings.TrimSpace(initialDeepLink) != "" {
			if dlErr := h.HandleDeepLink(runCtx, initialDeepLink); dlErr != nil {
				log.Printf("Initial deep link failed: %v", dlErr)
			}
		}
	}()

	if ShouldDisableTray(h.cfg.NoTray, runtime.GOOS, os.Getenv) {
		if !h.cfg.NoTray && runtime.GOOS == "linux" && os.Getenv("CHEMDESKTOP_NO_TRAY") == "" {
			log.Println("System tray disabled: no active desktop session detected (running headless).")
		}
		<-runCtx.Done()
	} else {
		SetMacOSURLHandler(func(rawURL string) {
			_ = OpenBrowserURL(h.auth.DashboardURL(h.baseURL))
			go func() {
				_ = h.HandleDeepLink(runCtx, rawURL)
			}()
		})
		registerOSURLHandler()

		var modActs []TrayAction
		for _, mod := range h.activeModules() {
			modActs = append(modActs, mod.TrayActions()...)
		}

		trayHostReady := waitForTrayHost(runCtx, func() {
			log.Println("No system tray host found (org.kde.StatusNotifierWatcher is not on the session bus, as on WSL or GNOME without the AppIndicator extension). " +
				"ChemDesktop keeps running without a tray icon and adds one if a tray host appears. Quit with Ctrl+C; set CHEMDESKTOP_NO_TRAY=1 or pass --no-tray to skip the tray.")
		})
		if trayHostReady {
			runTray(runCtx, TrayConfig{
				AssetsFS:   h.cfg.AssetsFS,
				ModuleActs: modActs,
				OpenApp: func() {
					_ = OpenBrowserURL(h.auth.DashboardURL(h.baseURL))
				},
				ExitApp: func() {
					cancel()
				},
			}, h.tray)
		}
	}

	cancel()
	SetMacOSURLHandler(nil)
	wg.Wait()

	for _, mod := range h.activeModules() {
		shutdownCtx, shutdownCancel := context.WithTimeout(context.Background(), 3*time.Second)
		_ = mod.Shutdown(shutdownCtx)
		shutdownCancel()
	}

	auth.Cleanup()
	if logCloser != nil {
		_ = logCloser.Close()
	}
	return 0
}
