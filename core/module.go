package core

import (
	"context"
	"io/fs"
	"net/http"
	"net/url"

	"github.com/Chemotion/ChemDesktop/core/config"
	"github.com/spf13/cobra"
)

// ModuleMeta describes a compile-time ChemDesktop module for UI tabs and host introspection.
type ModuleMeta struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Description string `json:"description"`
	Enabled     bool   `json:"enabled"`
	ScriptURL   string `json:"scriptUrl,omitempty"`
	StyleURL    string `json:"styleUrl,omitempty"`
}

// TrayAction declares a static system tray slot owned by a module.
// All slots are pre-allocated at tray initialization and may be shown/hidden or
// retitled at runtime via HostContext.UpdateTrayItem.
type TrayAction struct {
	ID      string
	Title   string
	Tooltip string
	Hidden  bool
	OnClick func(ctx context.Context)
}

// StatusSnapshot holds a point-in-time snapshot of footer status and update state.
type StatusSnapshot struct {
	StatusText   string     `json:"statusText"`
	ProgressPct  float64    `json:"progressPct"`
	ProgressText string     `json:"progressText"`
	IsProcessing bool       `json:"isProcessing"`
	Revision     int64      `json:"revision"`
	StatusSeq    uint64     `json:"statusSeq"`
	AppVersion   string     `json:"appVersion"`
	Update       UpdateInfo `json:"update"`
}

// HostContext exposes host capabilities cleanly to modules without circular imports.
type HostContext interface {
	AppVersion() string
	BaseURL() string
	AppDataDir() string
	ModuleDataDir(moduleID string) string
	Tokens() config.TokenStore
	HTTPClient() *http.Client
	ClientInfo() string
	RedactError(err error, secrets ...string) error
	Notify(title, message string)
	SetStatus(statusText string, progressPct float64, progressText string, isProcessing bool)
	MarkUpdated()
	StatusSnapshot() StatusSnapshot
	UpdateTrayItem(id, title string, visible bool)
	OpenBrowserURL(rawURL string) error
	OpenModuleTab(moduleID string) error
}

// Module defines the contract implemented by each ChemDesktop functional module.
type Module interface {
	Meta() ModuleMeta
	RegisterRoutes(mux *http.ServeMux, wrap func(http.HandlerFunc) http.HandlerFunc)
	HandleDeepLink(ctx context.Context, action string, query url.Values, rawURL string) error
	TrayActions() []TrayAction
	Start(ctx context.Context) error
	Shutdown(ctx context.Context) error
}

// SubcommandModule may be implemented by modules that register headless Cobra CLI
// subcommands (e.g., "chemdesktop mcp-bridge ...") on the root command tree.
type SubcommandModule interface {
	Commands() []*cobra.Command
}

// UIModule may be implemented by modules that embed static frontend assets
// mounted by the host under /modules/<id>/.
type UIModule interface {
	FrontendFS() (fs.FS, error)
}
