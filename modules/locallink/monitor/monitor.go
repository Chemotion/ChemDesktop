package monitor

import (
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/Chemotion/ChemDesktop/core/config"
	"github.com/Chemotion/ChemDesktop/modules/locallink/db"
)

type fileStatCache struct {
	size    int64
	modTime time.Time
	hash    string
}

var (
	statCache = make(map[string]fileStatCache)
	cacheLock sync.Mutex
)

// CalculateSHA256 returns the hexadecimal SHA256 hash of a file.
func CalculateSHA256(filePath string) (string, error) {
	f, err := os.Open(filePath)
	if err != nil {
		return "", err
	}
	defer f.Close()

	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return fmt.Sprintf("%x", h.Sum(nil)), nil
}

// FormatBytes formats a byte size to a human-readable string.
func FormatBytes(bytes int64) string {
	const scale = 1024
	orders := []string{"B", "kB", "MB", "GB", "TB"}
	orderIndex := 0
	val := float64(bytes)
	for val >= scale && orderIndex < len(orders)-1 {
		val /= scale
		orderIndex++
	}
	if orderIndex == 0 {
		return fmt.Sprintf("%d B", bytes) // whole bytes: "16 B", not "16.00 B"
	}
	return fmt.Sprintf("%.2f %s", val, orders[orderIndex])
}

func isWithinBase(target, base string) bool {
	if target == base {
		return true
	}

	// Enforce directory separator suffix to avoid partial matching bypasses (e.g. /sandbox-bypass vs /sandbox/)
	sep := string(filepath.Separator)
	if !strings.HasSuffix(base, sep) {
		base += sep
	}

	return strings.HasPrefix(target, base)
}

func resolvePathWithAncestors(p string) (string, error) {
	clean := filepath.Clean(p)
	if resolved, err := filepath.EvalSymlinks(clean); err == nil {
		return filepath.Clean(resolved), nil
	} else if !errors.Is(err, os.ErrNotExist) {
		return "", err
	}

	cur := clean
	var missingParts []string
	for {
		parent := filepath.Dir(cur)
		if parent == cur {
			return "", os.ErrNotExist
		}
		missingParts = append(missingParts, filepath.Base(cur))
		cur = parent

		resolved, err := filepath.EvalSymlinks(cur)
		if err == nil {
			for i, j := 0, len(missingParts)-1; i < j; i, j = i+1, j-1 {
				missingParts[i], missingParts[j] = missingParts[j], missingParts[i]
			}
			joined := filepath.Join(append([]string{resolved}, missingParts...)...)
			return filepath.Clean(joined), nil
		}
		if !errors.Is(err, os.ErrNotExist) {
			return "", err
		}
	}
}

// IsSafePath verifies that a target file path resides strictly inside baseDir, preventing directory traversal and symlink escapes.
func IsSafePath(targetPath, baseDir string) bool {
	cleanTarget, err := filepath.Abs(targetPath)
	if err != nil {
		return false
	}
	cleanBase, err := filepath.Abs(baseDir)
	if err != nil {
		return false
	}

	if !isWithinBase(cleanTarget, cleanBase) {
		return false
	}

	resolvedTarget, err := resolvePathWithAncestors(cleanTarget)
	if err != nil {
		return false
	}
	resolvedBase, err := resolvePathWithAncestors(cleanBase)
	if err != nil {
		return false
	}

	return isWithinBase(resolvedTarget, resolvedBase)
}

// MonitorTrackedFiles checks all tracked downloads and flags edits if file hashes differ.
// It returns true if any tracked record was updated.
func MonitorTrackedFiles() bool {
	list, err := db.LoadDownloads()
	if err != nil {
		return false
	}

	activePaths := make(map[string]struct{}, len(list))
	changed := false
	for _, item := range list {
		activePaths[item.FilePath] = struct{}{}

		stat, err := os.Stat(item.FilePath)
		if err != nil {
			if os.IsNotExist(err) && item.IsEdited {
				if uErr := db.UpdateEditStatus(item.FileId, false, item.FileSize); uErr == nil {
					changed = true
				}
			}
			continue
		}

		// Thread-safe cache check
		cacheLock.Lock()
		cached, found := statCache[item.FilePath]
		cacheLock.Unlock()

		var currentSum string
		if found && cached.size == stat.Size() && cached.modTime.Equal(stat.ModTime()) {
			currentSum = cached.hash
		} else {
			var hashErr error
			currentSum, hashErr = CalculateSHA256(item.FilePath)
			if hashErr != nil {
				continue
			}
			cacheLock.Lock()
			statCache[item.FilePath] = fileStatCache{
				size:    stat.Size(),
				modTime: stat.ModTime(),
				hash:    currentSum,
			}
			cacheLock.Unlock()
		}

		isEdited := currentSum != item.FileSumOnDownload && !item.IsKept
		if item.IsEdited != isEdited {
			if uErr := db.UpdateEditStatus(item.FileId, isEdited, FormatBytes(stat.Size())); uErr == nil {
				changed = true
			}
		}
	}

	cacheLock.Lock()
	for cachedPath := range statCache {
		if _, ok := activePaths[cachedPath]; !ok {
			delete(statCache, cachedPath)
		}
	}
	cacheLock.Unlock()

	return changed
}

// CleanupEmptyDirectories deletes empty subfolders recursively up to the download root.
func CleanupEmptyDirectories(startDir string) {
	root := config.GetDownloadDirectory()
	cleanStart, err1 := filepath.Abs(startDir)
	cleanRoot, err2 := filepath.Abs(root)
	if err1 != nil || err2 != nil {
		return
	}

	// Enforce trailing slash constraint
	if !strings.HasSuffix(cleanRoot, string(filepath.Separator)) {
		cleanRoot += string(filepath.Separator)
	}

	currentDir := cleanStart
	for {
		// Stop if path escapes the download root or matches the root itself
		if len(currentDir) <= len(cleanRoot) || !strings.HasPrefix(currentDir, cleanRoot) {
			break
		}

		entries, err := os.ReadDir(currentDir)
		if err != nil || len(entries) > 0 {
			break
		}

		// Delete the empty directory
		if err := os.Remove(currentDir); err != nil {
			break
		}

		// Move up
		currentDir = filepath.Dir(currentDir)
	}
}

const maxFilenameCollisions = 10000

func createUniqueFile(dir, filename string) (*os.File, string, error) {
	base := filepath.Join(dir, filename)
	ext := filepath.Ext(base)
	nameWithoutExt := base[:len(base)-len(ext)]

	candidate := base
	for counter := 1; counter <= maxFilenameCollisions; counter++ {
		f, err := os.OpenFile(candidate, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0644)
		if err == nil {
			return f, candidate, nil
		}
		if !errors.Is(err, os.ErrExist) {
			return nil, "", err
		}
		candidate = fmt.Sprintf("%s-%d%s", nameWithoutExt, counter, ext)
	}
	return nil, "", fmt.Errorf("too many filename collisions for %q", filename)
}

// DuplicateAndRenameFile duplicates an existing file, registers it, and returns the metadata.
func DuplicateAndRenameFile(source db.DownloadModel, newName string) (*db.DownloadModel, error) {
	baseDir := config.GetDownloadDirectory()
	if !IsSafePath(source.FilePath, baseDir) {
		return nil, errors.New("security check failed: source file escapes base directory")
	}

	if newName == "" || newName == "." || newName == ".." || strings.ContainsAny(newName, `\/:*?"<>|`) {
		return nil, errors.New("invalid character in filename")
	}

	dir := filepath.Dir(source.FilePath)
	destCandidate := filepath.Join(dir, newName)
	if !IsSafePath(destCandidate, baseDir) {
		return nil, errors.New("security check failed: target file escapes base directory")
	}

	// Copy content into atomically created unique destination file
	srcFile, err := os.Open(source.FilePath)
	if err != nil {
		return nil, err
	}
	defer srcFile.Close()

	destFile, destPath, err := createUniqueFile(dir, newName)
	if err != nil {
		return nil, err
	}

	if _, err := io.Copy(destFile, srcFile); err != nil {
		_ = destFile.Close()
		_ = os.Remove(destPath)
		return nil, err
	}
	if err := destFile.Close(); err != nil {
		_ = os.Remove(destPath)
		return nil, err
	}

	hash, err := CalculateSHA256(destPath)
	if err != nil {
		return nil, err
	}

	stat, err := os.Stat(destPath)
	if err != nil {
		return nil, err
	}

	newId := db.NewFileID()
	newDownload := db.DownloadModel{
		FileId:                newId,
		FileName:              filepath.Base(destPath),
		OriginalFileName:      source.OriginalFileName,
		FilePath:              destPath,
		FileSumOnDownload:     hash,
		FileSize:              FormatBytes(stat.Size()),
		FileDownloadTimeStamp: time.Now(),
		IsEdited:              false,
		IsCreated:             true,
		IsKept:                false,
		Exp:                   source.Exp,
		Origin:                source.Origin,
		Path:                  source.Path,
		Token:                 source.Token,
		SourceUrl:             source.SourceUrl,
	}

	if err := db.AppendDownload(newDownload); err != nil {
		return nil, err
	}

	return &newDownload, nil
}

// pruneMissingDownloads removes tracked DB records whose local files no longer exist on disk,
// evicts their entries from statCache, and cleans up resulting empty directories.
func pruneMissingDownloads() (int, []db.DownloadModel, error) {
	root := config.GetDownloadDirectory()
	tracked, err := db.LoadDownloads()
	if err != nil {
		return 0, nil, err
	}

	var missingIDs []float64
	var missingPaths []string
	cleanDirs := make(map[string]struct{})
	remaining := make([]db.DownloadModel, 0, len(tracked))

	for _, item := range tracked {
		if _, err := os.Stat(item.FilePath); errors.Is(err, os.ErrNotExist) {
			missingIDs = append(missingIDs, item.FileId)
			missingPaths = append(missingPaths, item.FilePath)
			if IsSafePath(item.FilePath, root) {
				cleanDirs[filepath.Dir(item.FilePath)] = struct{}{}
			}
			continue
		}
		remaining = append(remaining, item)
	}

	if len(missingIDs) > 0 {
		if err := db.DeleteDownloadsByIDs(missingIDs); err != nil {
			return 0, nil, err
		}

		cacheLock.Lock()
		for _, p := range missingPaths {
			delete(statCache, p)
		}
		cacheLock.Unlock()

		for dir := range cleanDirs {
			CleanupEmptyDirectories(dir)
		}
	}

	return len(missingIDs), remaining, nil
}

// PruneMissingDownloads removes tracked download entries whose files are missing from disk.
func PruneMissingDownloads() (int, error) {
	pruned, _, err := pruneMissingDownloads()
	return pruned, err
}

// ScanFolderForNewFiles scans the download directory for untracked files, matching them with active origins.
func ScanFolderForNewFiles() (int, int, error) {
	root := config.GetDownloadDirectory()
	missingCount, updatedTracked, err := pruneMissingDownloads()
	if err != nil {
		return 0, 0, err
	}

	var newCount int

	// Rebuild track cache after pruning missing files
	trackedPaths := make(map[string]struct{}, len(updatedTracked))
	for _, item := range updatedTracked {
		trackedPaths[item.FilePath] = struct{}{}
	}

	// Scan the folder structure
	err = filepath.Walk(root, func(path string, info os.FileInfo, err error) error {
		if err != nil || info.IsDir() {
			return nil
		}

		if strings.HasSuffix(info.Name(), "~") || !IsSafePath(path, root) {
			return nil
		}

		if _, ok := trackedPaths[path]; !ok {
			// Untracked file. Find the most recent file in the same directory to link metadata.
			dir := filepath.Dir(path)
			var match db.DownloadModel
			var latest time.Time

			for _, item := range updatedTracked {
				if filepath.Dir(item.FilePath) == dir {
					if item.FileDownloadTimeStamp.After(latest) {
						latest = item.FileDownloadTimeStamp
						match = item
					}
				}
			}

			// If we have a match in the same directory, we link it!
			if !latest.IsZero() {
				hash, err := CalculateSHA256(path)
				if err != nil {
					return nil
				}
				newDownload := db.DownloadModel{
					FileId:                db.NewFileID(),
					FileName:              filepath.Base(path),
					OriginalFileName:      filepath.Base(path),
					FilePath:              path,
					FileSumOnDownload:     hash,
					FileSize:              FormatBytes(info.Size()),
					FileDownloadTimeStamp: info.ModTime(),
					IsEdited:              false,
					IsCreated:             true,
					IsKept:                false,
					Exp:                   match.Exp,
					Origin:                match.Origin,
					Path:                  match.Path,
					Token:                 match.Token,
					SourceUrl:             match.SourceUrl,
				}
				if err := db.AppendDownload(newDownload); err != nil {
					return err
				}
				updatedTracked = append(updatedTracked, newDownload)
				trackedPaths[path] = struct{}{}
				newCount++
			}
		}
		return nil
	})

	if err != nil {
		return 0, 0, err
	}

	return newCount, missingCount, nil
}
