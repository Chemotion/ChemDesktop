package locallink

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"sort"
	"strings"
	"sync"
	"sync/atomic"

	"github.com/Chemotion/ChemDesktop/core"
	"github.com/Chemotion/ChemDesktop/core/config"
	"github.com/Chemotion/ChemDesktop/modules/locallink/db"
	"github.com/Chemotion/ChemDesktop/modules/locallink/monitor"
)

const maxPendingDownloads = 16

type FolderGroup struct {
	Name  string             `json:"name"`
	Path  string             `json:"path"`
	Files []db.DownloadModel `json:"files"`
}

type OriginGroup struct {
	Origin  string             `json:"origin"`
	Files   []db.DownloadModel `json:"files"`
	Folders []FolderGroup      `json:"folders"`
}

// Module implements core.Module for editing Chemotion ELN files locally.
type Module struct {
	host             core.HostContext
	transferMu       sync.Mutex
	pendingDownloads atomic.Int32

	ctxMu  sync.RWMutex
	modCtx context.Context
	wg     sync.WaitGroup
	cancel context.CancelFunc
}

// New constructs the LocalLink module bound to host.
func New(host core.HostContext) *Module {
	return &Module{
		host:   host,
		modCtx: context.Background(),
	}
}

func (m *Module) runtimeCtx() context.Context {
	m.ctxMu.RLock()
	ctx := m.modCtx
	m.ctxMu.RUnlock()
	if ctx == nil {
		return context.Background()
	}
	return ctx
}

func (m *Module) Meta() core.ModuleMeta {
	return core.ModuleMeta{
		ID:          "locallink",
		Name:        "Local Files",
		Description: "Edit Chemotion ELN files locally and upload changes back.",
		Enabled:     config.IsModuleEnabled("locallink"),
	}
}

func (m *Module) TrayActions() []core.TrayAction {
	return []core.TrayAction{
		{
			ID:      "locallink.upload_delete",
			Title:   "Upload & Delete",
			Tooltip: "Upload all edited files and remove local copies",
			OnClick: func(context.Context) {
				m.triggerUpload("delete")
			},
		},
		{
			ID:      "locallink.upload_keep",
			Title:   "Upload & Keep",
			Tooltip: "Upload all edited files and keep local copies",
			OnClick: func(context.Context) {
				m.triggerUpload("")
			},
		},
	}
}

func (m *Module) HandleDeepLink(_ context.Context, action string, query url.Values, _ string) error {
	switch strings.ToLower(strings.TrimSpace(action)) {
	case "", "open":
	default:
		return fmt.Errorf("unsupported locallink action %q", action)
	}
	targetURL := query.Get("url")
	if strings.TrimSpace(targetURL) == "" {
		return fmt.Errorf("missing url parameter in chemotion deep link")
	}
	deepLinkPath := query.Get("path")
	if !m.enqueueDeepLink(targetURL, deepLinkPath) {
		return fmt.Errorf("too many pending downloads")
	}
	return nil
}

func (m *Module) Start(ctx context.Context) error {
	config.EnsureDownloadDirectory()
	if pruned, err := monitor.PruneMissingDownloads(); err == nil && pruned > 0 {
		m.host.MarkUpdated()
	}

	modCtx, cancel := context.WithCancel(ctx)
	m.ctxMu.Lock()
	m.modCtx = modCtx
	m.cancel = cancel
	m.ctxMu.Unlock()

	m.wg.Add(1)
	go func() {
		defer m.wg.Done()
		ticker := make5sTicker()
		defer ticker.Stop()
		for {
			select {
			case <-modCtx.Done():
				return
			case <-ticker.C:
				if monitor.MonitorTrackedFiles() {
					m.host.MarkUpdated()
				}
			}
		}
	}()
	return nil
}

func (m *Module) Shutdown(_ context.Context) error {
	m.ctxMu.RLock()
	cancel := m.cancel
	m.ctxMu.RUnlock()
	if cancel != nil {
		cancel()
	}
	m.wg.Wait()
	return db.CloseDB()
}

func (m *Module) RegisterRoutes(mux *http.ServeMux, wrap func(http.HandlerFunc) http.HandlerFunc) {
	mux.HandleFunc("/api/modules/locallink/downloads", wrap(m.handleGetDownloads))
	mux.HandleFunc("/api/modules/locallink/open", wrap(m.handleOpenFile))
	mux.HandleFunc("/api/modules/locallink/open-dir", wrap(m.handleOpenDir))
	mux.HandleFunc("/api/modules/locallink/upload", wrap(m.handleUpload))
	mux.HandleFunc("/api/modules/locallink/upload-all", wrap(m.handleUploadAll))
	mux.HandleFunc("/api/modules/locallink/delete", wrap(m.handleDelete))
	mux.HandleFunc("/api/modules/locallink/duplicate", wrap(m.handleDuplicate))
	mux.HandleFunc("/api/modules/locallink/clear-all", wrap(m.handleClearAll))
	mux.HandleFunc("/api/modules/locallink/scan", wrap(m.handleScan))
	mux.HandleFunc("/api/modules/locallink/handlers", wrap(m.handleFileHandlers))
}

// GroupDownloads groups database models by origin and virtual folder paths.
func GroupDownloads(items []db.DownloadModel) []OriginGroup {
	groupsMap := make(map[string]*OriginGroup)

	for _, item := range items {
		originKey := strings.TrimSpace(strings.ToLower(item.Origin))
		if originKey == "" {
			originKey = "unknown"
		}

		g, ok := groupsMap[originKey]
		if !ok {
			originName := item.Origin
			if strings.TrimSpace(originName) == "" {
				originName = "Unknown"
			}
			g = &OriginGroup{Origin: originName}
			groupsMap[originKey] = g
		}

		if item.Path == "" {
			g.Files = append(g.Files, item)
		} else {
			found := false
			for idx, fold := range g.Folders {
				if fold.Path == item.Path {
					g.Folders[idx].Files = append(g.Folders[idx].Files, item)
					found = true
					break
				}
			}
			if !found {
				g.Folders = append(g.Folders, FolderGroup{
					Name:  item.Path,
					Path:  item.Path,
					Files: []db.DownloadModel{item},
				})
			}
		}
	}

	var result []OriginGroup
	for _, g := range groupsMap {
		sort.Slice(g.Files, func(i, j int) bool {
			return g.Files[i].FileDownloadTimeStamp.After(g.Files[j].FileDownloadTimeStamp)
		})
		for fIdx := range g.Folders {
			sort.Slice(g.Folders[fIdx].Files, func(i, j int) bool {
				return g.Folders[fIdx].Files[i].FileDownloadTimeStamp.After(g.Folders[fIdx].Files[j].FileDownloadTimeStamp)
			})
		}
		sort.Slice(g.Folders, func(i, j int) bool {
			return g.Folders[i].Name < g.Folders[j].Name
		})
		result = append(result, *g)
	}

	sort.Slice(result, func(i, j int) bool {
		return strings.ToLower(result[i].Origin) < strings.ToLower(result[j].Origin)
	})
	return result
}
