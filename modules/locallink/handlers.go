package locallink

import (
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/Chemotion/ChemDesktop/core"
	"github.com/Chemotion/ChemDesktop/core/config"
	"github.com/Chemotion/ChemDesktop/modules/locallink/db"
	"github.com/Chemotion/ChemDesktop/modules/locallink/monitor"
)

func (m *Module) handleGetDownloads(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}
	list, err := db.LoadDownloads()
	if err != nil {
		log.Printf("locallink: downloads load failed: %v", err)
		http.Error(w, "Internal server error", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(GroupDownloads(list))
}

func (m *Module) handleOpenFile(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}
	path := r.URL.Query().Get("path")
	if path == "" && r.Body != nil {
		var body struct {
			Path string `json:"path"`
		}
		if err := core.DecodeJSONBody(r, &body, false); err == nil {
			path = body.Path
		}
	}
	if strings.TrimSpace(path) == "" {
		http.Error(w, "Missing path parameter", http.StatusBadRequest)
		return
	}
	if err := openFileInOS(path); err != nil {
		log.Printf("locallink: open-file failed: %v", err)
		http.Error(w, "Unable to open file", http.StatusBadRequest)
		return
	}
	w.WriteHeader(http.StatusOK)
}

func (m *Module) handleOpenDir(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}
	path := r.URL.Query().Get("path")
	if path == "" && r.Body != nil {
		var body struct {
			Path string `json:"path"`
		}
		if err := core.DecodeJSONBody(r, &body, false); err == nil {
			path = body.Path
		}
	}
	if strings.TrimSpace(path) == "" {
		http.Error(w, "Missing path parameter", http.StatusBadRequest)
		return
	}
	if err := openDirInOS(path); err != nil {
		log.Printf("locallink: open-dir failed: %v", err)
		http.Error(w, "Unable to open directory", http.StatusBadRequest)
		return
	}
	w.WriteHeader(http.StatusOK)
}

func (m *Module) handleDuplicate(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}
	fileIdStr := r.URL.Query().Get("fileId")
	fileId, err := strconv.ParseFloat(fileIdStr, 64)
	if err != nil {
		http.Error(w, "Invalid fileId", http.StatusBadRequest)
		return
	}

	target, found, err := db.GetDownloadByID(fileId)
	if err != nil {
		log.Printf("locallink: duplicate lookup failed: %v", err)
		http.Error(w, "Internal server error", http.StatusInternalServerError)
		return
	}
	if !found {
		http.Error(w, "File not found", http.StatusNotFound)
		return
	}

	ext := filepath.Ext(target.FileName)
	nameWithoutExt := target.FileName[:len(target.FileName)-len(ext)]
	newName := nameWithoutExt + "_copy" + ext

	newFile, err := monitor.DuplicateAndRenameFile(target, newName)
	if err != nil {
		log.Printf("locallink: duplicate failed: %v", err)
		http.Error(w, "Failed to duplicate file", http.StatusInternalServerError)
		return
	}

	m.host.SetStatus(fmt.Sprintf("File duplicated successfully as '%s'", newFile.FileName), 100, "", false)
	m.host.MarkUpdated()
	w.WriteHeader(http.StatusOK)
}

func (m *Module) handleDelete(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}
	fileIdStr := r.URL.Query().Get("fileId")
	fileId, err := strconv.ParseFloat(fileIdStr, 64)
	if err != nil {
		http.Error(w, "Invalid fileId", http.StatusBadRequest)
		return
	}

	if !m.transferMu.TryLock() {
		http.Error(w, "Cannot delete file while a transfer is in progress", http.StatusConflict)
		return
	}
	defer m.transferMu.Unlock()

	target, found, err := db.DeleteDownload(fileId)
	if err != nil {
		log.Printf("locallink: delete failed: %v", err)
		http.Error(w, "Internal server error", http.StatusInternalServerError)
		return
	}
	if !found {
		http.Error(w, "File not found", http.StatusNotFound)
		return
	}

	baseDir := config.GetDownloadDirectory()
	if monitor.IsSafePath(target.FilePath, baseDir) {
		_ = os.Remove(target.FilePath)
		_ = os.Remove(target.FilePath + "~")
		monitor.CleanupEmptyDirectories(filepath.Dir(target.FilePath))
	}

	m.host.SetStatus("File deleted locally", 100, "", false)
	m.host.MarkUpdated()
	w.WriteHeader(http.StatusOK)
}

func (m *Module) handleUpload(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}
	role := r.URL.Query().Get("role")
	fileIdStr := r.URL.Query().Get("fileId")

	var fileId float64
	hasFileId := false
	if fileIdStr != "" {
		var parseErr error
		fileId, parseErr = strconv.ParseFloat(fileIdStr, 64)
		if parseErr != nil {
			http.Error(w, "Invalid fileId", http.StatusBadRequest)
			return
		}
		hasFileId = true
	}

	if !m.transferMu.TryLock() {
		http.Error(w, "Another transfer is already in progress", http.StatusConflict)
		return
	}

	m.wg.Add(1)
	go func() {
		defer m.wg.Done()
		title := m.runUploadLocked(role, fileId, hasFileId)
		m.transferMu.Unlock()
		if title != "" {
			m.host.Notify(title, "")
		}
	}()
	w.WriteHeader(http.StatusOK)
}

func (m *Module) handleUploadAll(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}
	role := r.URL.Query().Get("role")
	if role == "" && r.Body != nil {
		var body struct {
			Role string `json:"role"`
		}
		if err := core.DecodeJSONBody(r, &body, false); err == nil {
			role = body.Role
		}
	}

	if !m.transferMu.TryLock() {
		http.Error(w, "Another transfer is already in progress", http.StatusConflict)
		return
	}

	m.wg.Add(1)
	go func() {
		defer m.wg.Done()
		title := m.runUploadLocked(role, 0, false)
		m.transferMu.Unlock()
		if title != "" {
			m.host.Notify(title, "")
		}
	}()
	w.WriteHeader(http.StatusOK)
}

func (m *Module) handleScan(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}
	newAdded, missingRemoved, err := monitor.ScanFolderForNewFiles()
	if err != nil {
		log.Printf("locallink: scan failed: %v", err)
		http.Error(w, "Failed to scan folder", http.StatusInternalServerError)
		return
	}

	msg := fmt.Sprintf("Scan complete. %d new files added", newAdded)
	if missingRemoved > 0 {
		msg += fmt.Sprintf(", %d missing files removed", missingRemoved)
	}
	msg += "."

	m.host.SetStatus(msg, 100, "", false)
	m.host.Notify(msg, "")
	m.host.MarkUpdated()
	w.WriteHeader(http.StatusOK)
}

func (m *Module) handleClearAll(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}
	if !m.transferMu.TryLock() {
		http.Error(w, "Cannot clear downloads while a transfer is in progress", http.StatusConflict)
		return
	}
	defer m.transferMu.Unlock()

	list, err := db.LoadDownloads()
	if err != nil {
		log.Printf("locallink: clear-all load failed: %v", err)
		http.Error(w, "Internal server error", http.StatusInternalServerError)
		return
	}

	root := config.GetDownloadDirectory()
	dirs := make(map[string]bool)
	for _, item := range list {
		if monitor.IsSafePath(item.FilePath, root) {
			_ = os.Remove(item.FilePath)
			_ = os.Remove(item.FilePath + "~")
			dirs[filepath.Dir(item.FilePath)] = true
		}
	}

	if err := db.ClearDownloads(); err != nil {
		log.Printf("locallink: clear-all db clear failed: %v", err)
		http.Error(w, "Internal server error", http.StatusInternalServerError)
		return
	}

	for d := range dirs {
		monitor.CleanupEmptyDirectories(d)
	}

	if entries, readErr := os.ReadDir(root); readErr == nil {
		for _, entry := range entries {
			if !entry.IsDir() && strings.HasSuffix(entry.Name(), "~") {
				_ = os.Remove(filepath.Join(root, entry.Name()))
			}
		}
	}

	m.host.SetStatus("All downloads cleared", 100, "", false)
	m.host.MarkUpdated()
	w.WriteHeader(http.StatusOK)
}

func (m *Module) handleFileHandlers(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodGet:
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]interface{}{
			"handlers": config.GetFileHandlers(),
		})
	case http.MethodPost:
		var body struct {
			Extension  string   `json:"extension"`
			Executable string   `json:"executable"`
			Args       []string `json:"args"`
		}
		if err := core.DecodeJSONBody(r, &body, false); err != nil {
			http.Error(w, "Bad request", http.StatusBadRequest)
			return
		}
		normExt, saved, err := config.SetFileHandler(body.Extension, config.FileHandler{
			Executable: body.Executable,
			Args:       body.Args,
		})
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		m.host.SetStatus(fmt.Sprintf("Default application saved for %s", normExt), 100, "", false)
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]interface{}{
			"extension": normExt,
			"handler":   saved,
		})
	case http.MethodDelete:
		ext := r.URL.Query().Get("ext")
		if ext == "" && r.Body != nil {
			var body struct {
				Extension string `json:"extension"`
			}
			if err := core.DecodeJSONBody(r, &body, false); err == nil {
				ext = body.Extension
			}
		}
		if err := config.DeleteFileHandler(ext); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		normExt, _ := config.NormalizeExtension(ext)
		m.host.SetStatus(fmt.Sprintf("Removed default application for %s", normExt), 100, "", false)
		w.WriteHeader(http.StatusOK)
	default:
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
	}
}
