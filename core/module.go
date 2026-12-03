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

// TrayAction declares a system tray menu entry owned by a module.
//
// Modules register entries by returning them from Module.TrayActions. The tray
// menu is: "Open ChemDesktop", then every module's entries in module order, then
// a separator and "Quit ChemDesktop". Keep the menu short: offer an entry only
// for something the user must act on now (Hidden: true, then Show it through its
// Item when it applies), and leave routine actions to the module's tab in the app.
//
// All entries are created when the tray starts (adding and removing items at
// runtime is unreliable on Linux and macOS trays). To show, hide, retitle or grey
// out an entry later, give it an Item and change it through that handle. A
// variable number of entries (one per account, say) is a fixed number of hidden
// slots, each with its own Item.
type TrayAction struct {
	Title   string
	Tooltip string
	Hidden  bool
	// Item, if set, is the handle for changing this entry at runtime.
	Item *TrayItem
	// OnClick runs when the entry is clicked. Ignored when Children is set.
	OnClick func(ctx context.Context)
	// Children, if set, turn the entry into a submenu (one level deep).
	Children []TrayAction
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
	// SetAttention raises (text non-empty) or clears (text empty) something the
	// user should act on, under a key the module owns ("<moduleID>.<name>"). While
	// anything is raised the tray icon carries an alert dot, and the tray tooltip
	// lists every raised text, so hovering the icon tells the user what is waiting.
	SetAttention(key, text string)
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

// DefaultOffModule may be implemented by a module that stays off unless config.json
// switches it on (modules.<id>.enabled: true), for example because it needs
// server support that has not been released yet.
type DefaultOffModule interface {
	DefaultOff() bool
}

// moduleEnabledByDefault reports whether mod is on when config.json says nothing.
func moduleEnabledByDefault(mod Module) bool {
	if d, ok := mod.(DefaultOffModule); ok && d.DefaultOff() {
		return false
	}
	return true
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
