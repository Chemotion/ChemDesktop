package locallink

import (
	"errors"
	"fmt"
	"log"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/Chemotion/ChemDesktop/core/client"
	"github.com/Chemotion/ChemDesktop/core/config"
	"github.com/Chemotion/ChemDesktop/modules/locallink/db"
	"github.com/Chemotion/ChemDesktop/modules/locallink/monitor"
)

func make5sTicker() *time.Ticker {
	return time.NewTicker(5 * time.Second)
}

func (m *Module) enqueueDeepLink(targetURL, deepLinkPath string) bool {
	if m.pendingDownloads.Add(1) > maxPendingDownloads {
		m.pendingDownloads.Add(-1)
		return false
	}
	m.wg.Add(1)
	go func() {
		defer m.wg.Done()
		defer m.pendingDownloads.Add(-1)
		m.handleProcessUrl(targetURL, deepLinkPath)
	}()
	return true
}

func (m *Module) handleProcessUrl(inputUrl string, deepLinkPath string) {
	m.transferMu.Lock()
	notifyTitle := m.processUrlLocked(inputUrl, deepLinkPath)
	m.transferMu.Unlock()
	if notifyTitle != "" {
		m.host.Notify(notifyTitle, "")
	}
}

func (m *Module) processUrlLocked(inputUrl string, deepLinkPath string) string {
	m.host.SetStatus("Processing URL...", 0, "Initializing", true)
	m.host.Notify("Downloading File...", "")

	decodedUrl, err := client.ParseUrl(inputUrl)
	if err != nil {
		m.host.SetStatus("Invalid URL format!", 0, "", false)
		return "Invalid URL format!"
	}

	token := client.ExtractAuthToken(decodedUrl)
	if token == "" {
		m.host.SetStatus("Failed to extract token!", 0, "", false)
		return "Failed to extract token!"
	}

	origin := client.ExtractOriginHost(decodedUrl)
	safeOrigin := client.SanitizeHostForPath(origin)
	baseDir := config.GetDownloadDirectory()
	destFolder := filepath.Join(baseDir, safeOrigin)

	if deepLinkPath != "" {
		normalized := strings.ReplaceAll(deepLinkPath, `\`, "/")
		for _, seg := range strings.Split(normalized, "/") {
			if seg == "" || seg == "." || seg == ".." {
				continue
			}
			destFolder = filepath.Join(destFolder, seg)
		}
	}

	if !monitor.IsSafePath(destFolder, baseDir) {
		m.host.SetStatus("Invalid destination path!", 0, "", false)
		return "Invalid destination path!"
	}
	if err := os.MkdirAll(destFolder, 0755); err != nil {
		log.Printf("locallink: failed to create directory: %v", err)
		m.host.SetStatus("Failed to download file", 0, "", false)
		return "Failed to download file"
	}
	destPath := filepath.Join(destFolder, "download.bin")

	progressCallback := func(bytesRead int64, totalBytes int64, pct float64) {
		pctText := "Progress: "
		if pct >= 0 {
			pctText += fmt.Sprintf("%.1f%%", pct)
		}
		m.host.SetStatus(
			fmt.Sprintf("Downloaded %s of %s.", monitor.FormatBytes(bytesRead), monitor.FormatBytes(totalBytes)),
			pct,
			pctText,
			true,
		)
	}

	finalPath, err := client.DownloadFileContext(m.runtimeCtx(), decodedUrl, destPath, progressCallback)
	if err != nil {
		log.Printf("locallink: download failed: %v", client.RedactError(err, token))
		m.host.SetStatus("Failed to download file", 0, "", false)
		return "Failed to download file"
	}

	if !monitor.IsSafePath(finalPath, baseDir) {
		_ = os.Remove(finalPath)
		m.host.SetStatus("Failed to download file", 0, "", false)
		return "Failed to download file"
	}

	exp := client.DecodeTokenExpiration(token)
	hash, _ := monitor.CalculateSHA256(finalPath)
	fileSize := monitor.FormatBytes(0)
	if stat, statErr := os.Stat(finalPath); statErr == nil {
		fileSize = monitor.FormatBytes(stat.Size())
	} else {
		log.Printf("locallink: stat failed for %s: %v", finalPath, statErr)
	}

	newDownload := db.DownloadModel{
		FileId:                db.NewFileID(),
		FileName:              filepath.Base(finalPath),
		OriginalFileName:      filepath.Base(finalPath),
		FilePath:              finalPath,
		FileSumOnDownload:     hash,
		FileSize:              fileSize,
		FileDownloadTimeStamp: time.Now(),
		IsEdited:              false,
		IsCreated:             false,
		Exp:                   exp,
		Origin:                origin,
		Path:                  deepLinkPath,
		Token:                 token,
		SourceUrl:             decodedUrl,
	}

	if err := db.AppendDownload(newDownload); err != nil {
		log.Printf("locallink: failed to append download: %v", err)
	}
	m.host.MarkUpdated()

	if openErr := openFileInOS(finalPath); openErr != nil {
		log.Printf("locallink: open file failed: %v", openErr)
		m.host.SetStatus("File downloaded, but failed to open with configured application", 100, "Done", false)
		return "File downloaded successfully!"
	}

	m.host.SetStatus("File downloaded successfully!", 100, "Done", false)
	return "File downloaded successfully!"
}

func buildUploadURL(sourceURL, token string) (string, error) {
	if token == "" {
		return "", errors.New("missing upload token")
	}
	u, err := url.Parse(sourceURL)
	if err != nil {
		return "", err
	}
	if (!strings.EqualFold(u.Scheme, "http") && !strings.EqualFold(u.Scheme, "https")) || u.Host == "" {
		return "", errors.New("invalid source url")
	}
	prefix := "/"
	if idx := strings.LastIndex(u.Path, "/"); idx >= 0 {
		prefix = u.Path[:idx+1]
	}
	escapedPrefix := (&url.URL{Path: prefix}).EscapedPath()
	u.Path = prefix + token
	u.RawPath = escapedPrefix + url.PathEscape(token)
	return u.String(), nil
}

func (m *Module) triggerUpload(role string) {
	if !m.transferMu.TryLock() {
		go m.host.Notify("Another transfer is already in progress", "")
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
}

func (m *Module) runUploadLocked(role string, fileId float64, hasFileId bool) string {
	m.host.SetStatus("Uploading File...", 0, "Initializing", true)

	list, err := db.LoadDownloads()
	if err != nil {
		log.Printf("locallink: upload load downloads failed: %v", err)
		m.host.SetStatus("Unexpected error!", 0, "", false)
		return "Unexpected error!"
	}

	var toUpload []db.DownloadModel

	if hasFileId {
		for _, item := range list {
			if item.FileId == fileId {
				if item.IsKept {
					m.host.SetStatus("Kept files can not be uploaded!", 0, "", false)
					return "Kept files can not be uploaded!"
				}
				sum, sumErr := monitor.CalculateSHA256(item.FilePath)
				if sumErr != nil {
					m.host.SetStatus("File access error!", 0, "", false)
					return "File access error!"
				}
				if !item.IsCreated && sum == item.FileSumOnDownload {
					m.host.SetStatus("Not edited yet!", 0, "", false)
					return "Not edited yet!"
				}
				toUpload = append(toUpload, item)
				break
			}
		}
	} else {
		for _, item := range list {
			if item.IsKept {
				continue
			}
			sum, sumErr := monitor.CalculateSHA256(item.FilePath)
			if sumErr != nil {
				continue
			}
			if item.IsCreated || sum != item.FileSumOnDownload {
				toUpload = append(toUpload, item)
			}
		}
	}

	if len(toUpload) == 0 {
		m.host.SetStatus("Not edited yet!", 0, "", false)
		return "Not edited yet!"
	}

	baseDir := config.GetDownloadDirectory()
	succeeded := 0
	failed := 0

	for _, item := range toUpload {
		if item.Exp > 0 && time.Now().Unix() > item.Exp {
			log.Printf("locallink: upload skipped expired fileId=%.0f", item.FileId)
			failed++
			continue
		}

		uploadUrl, urlErr := buildUploadURL(item.SourceUrl, item.Token)
		if urlErr != nil {
			log.Printf("locallink: upload URL build failed for fileId=%.0f: %v", item.FileId, client.RedactError(urlErr, item.Token))
			failed++
			continue
		}

		progressCb := func(bytesRead int64, totalBytes int64, pct float64) {
			pctText := "Progress: "
			if pct >= 0 {
				pctText += fmt.Sprintf("%.1f%%", pct)
			}
			m.host.SetStatus(
				fmt.Sprintf("Uploaded %s of %s.", monitor.FormatBytes(bytesRead), monitor.FormatBytes(totalBytes)),
				pct,
				pctText,
				true,
			)
		}

		if err := client.UploadFileContext(m.runtimeCtx(), uploadUrl, item.FilePath, progressCb); err != nil {
			log.Printf("locallink: upload failed for fileId=%.0f: %v", item.FileId, client.RedactError(err, item.Token))
			failed++
			continue
		}

		if role == "delete" {
			if monitor.IsSafePath(item.FilePath, baseDir) {
				_ = os.Remove(item.FilePath)
				_ = os.Remove(item.FilePath + "~")
				monitor.CleanupEmptyDirectories(filepath.Dir(item.FilePath))
			}
			_, _, _ = db.DeleteDownload(item.FileId)
		} else {
			_ = db.MarkKept(item.FileId)
		}
		succeeded++
	}

	if succeeded > 0 {
		m.host.MarkUpdated()
	}

	switch {
	case failed == 0:
		m.host.SetStatus("File(s) uploaded successfully", 100, "Done", false)
		return "File(s) uploaded successfully"
	case succeeded > 0:
		msg := fmt.Sprintf("Uploaded %d file(s), %d failed", succeeded, failed)
		m.host.SetStatus(msg, 100, "Done", false)
		return "Failed to upload file(s)"
	default:
		m.host.SetStatus("Failed to upload file(s)", 0, "", false)
		return "Failed to upload file(s)"
	}
}
