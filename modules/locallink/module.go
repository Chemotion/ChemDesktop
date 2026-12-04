package locallink

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"os"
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
	transferring     atomic.Bool

	trayUpload *core.TrayItem
	trayMu     sync.Mutex
	trayShown  *trayUploadState // nil until first shown

	ctxMu  sync.RWMutex
	modCtx context.Context
	wg     sync.WaitGroup
	cancel context.CancelFunc
}

// New constructs the LocalLink module bound to host.
func New(host core.HostContext) *Module {
	return &Module{
		host:       host,
		modCtx:     context.Background(),
		trayUpload: core.NewTrayItem(),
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
			Title:   "Upload edited files",
			Tooltip: "Upload all edited files back to Chemotion ELN",
			Hidden:  true,
			Item:    m.trayUpload,
			Children: []core.TrayAction{
				{
					Title:   "Keep local copies",
					Tooltip: "Upload all edited files and keep the local copies",
					OnClick: func(context.Context) { m.triggerUpload("") },
				},
				{
					Title:   "Delete local copies",
					Tooltip: "Upload all edited files and remove the local copies",
					OnClick: func(context.Context) { m.triggerUpload("delete") },
				},
			},
		},
	}
}

// This module's SetAttention keys.
const (
	attentionUpload  = "locallink.upload"
	attentionExpired = "locallink.expired"
)

// uploadCounts reports how many tracked files an "upload all" would send (edited
// or newly created, not kept, upload link still valid, file still there) and how
// many edited files can no longer be uploaded because their link has expired.
func uploadCounts() (ready, expired int) {
	list, err := db.LoadDownloads()
	if err != nil {
		return 0, 0
	}
	for _, item := range list {
		if item.IsKept || !(item.IsEdited || item.IsCreated) {
			continue
		}
		// A deleted new file keeps IsCreated until the next scan; upload all
		// skips it (it cannot be read), so the tray must not offer it either.
		if _, err := os.Stat(item.FilePath); err != nil {
			continue
		}
		if uploadLinkExpired(item) {
			expired++
		} else {
			ready++
		}
	}
	return ready, expired
}

// trayUploadState is what the tray last showed for uploads.
type trayUploadState struct {
	count   int
	expired int
	busy    bool
}

// refreshUploadTray shows the tray's upload entry, with the file count, while
// there are edited files, and hides it otherwise; while a transfer runs the entry
// is greyed out. The count is also raised as attention (tray tooltip and alert
// dot). Nothing is sent when the state is unchanged.
func (m *Module) refreshUploadTray() {
	// Read under the lock too: a refresh that read before a concurrent one
	// (e.g. busy=true just before the transfer ended) must not apply after it.
	m.trayMu.Lock()
	defer m.trayMu.Unlock()
	ready, expired := uploadCounts()
	st := trayUploadState{count: ready, expired: expired, busy: m.transferring.Load()}
	if m.trayShown != nil && *m.trayShown == st {
		return
	}
	m.trayShown = &st

	switch st.expired {
	case 0:
		m.host.SetAttention(attentionExpired, "")
	case 1:
		m.host.SetAttention(attentionExpired, "1 edited file's upload link expired")
	default:
		m.host.SetAttention(attentionExpired, fmt.Sprintf("%d edited files' upload links expired", st.expired))
	}

	m.trayUpload.SetEnabled(!st.busy)
	switch st.count {
	case 0:
		m.trayUpload.Hide()
		m.host.SetAttention(attentionUpload, "")
		return
	case 1:
		m.trayUpload.Show("Upload 1 edited file")
		m.host.SetAttention(attentionUpload, "1 edited file to upload")
	default:
		m.trayUpload.Show(fmt.Sprintf("Upload %d edited files", st.count))
		m.host.SetAttention(attentionUpload, fmt.Sprintf("%d edited files to upload", st.count))
	}
}

// lockTransfer, tryLockTransfer and unlockTransfer guard downloads, uploads and
// deletions (one at a time) and keep the tray's upload entry greyed out meanwhile.
func (m *Module) lockTransfer() {
	m.transferMu.Lock()
	m.setTransferring(true)
}

func (m *Module) tryLockTransfer() bool {
	if !m.transferMu.TryLock() {
		return false
	}
	m.setTransferring(true)
	return true
}

func (m *Module) unlockTransfer() {
	m.setTransferring(false)
	m.transferMu.Unlock()
}

func (m *Module) setTransferring(busy bool) {
	m.transferring.Store(busy)
	m.refreshUploadTray()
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
	m.refreshUploadTray()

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
				m.refreshUploadTray()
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
