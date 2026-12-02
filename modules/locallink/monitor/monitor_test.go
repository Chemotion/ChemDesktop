package monitor

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"

	"github.com/Chemotion/ChemDesktop/core/config"
	"github.com/Chemotion/ChemDesktop/modules/locallink/db"
)

func TestIsSafePath(t *testing.T) {
	var baseDir string
	if runtime.GOOS == "windows" {
		baseDir = `C:\sandbox`
	} else {
		baseDir = `/sandbox`
	}

	cases := []struct {
		target   string
		expected bool
	}{
		// 1. Clean child path
		{filepath.Join(baseDir, "origin", "file.json"), true},
		// 2. Traversal path escaping base
		{filepath.Join(baseDir, "..", "etc", "passwd"), false},
		// 3. Partial prefix string matching attempt (e.g. /sandbox-bypass vs /sandbox/)
		{baseDir + "-bypass/file.json", false},
		// 4. Matches base directly
		{baseDir, true},
	}

	for _, tc := range cases {
		ok := IsSafePath(tc.target, baseDir)
		if ok != tc.expected {
			t.Errorf("for target %q and base %q, expected safe=%t, got safe=%t",
				tc.target, baseDir, tc.expected, ok)
		}
	}
}

func TestSHA256ChecksumAndByteFormatter(t *testing.T) {
	tempDir := t.TempDir()
	filePath := filepath.Join(tempDir, "test.txt")

	content := []byte("hello world")
	err := os.WriteFile(filePath, content, 0644)
	if err != nil {
		t.Fatalf("failed to create test file: %v", err)
	}

	// Expected SHA256 of "hello world"
	expectedHash := "b94d27b9934d3e08a52e52d7da7dabfac484efe37a5380ee9088f7ace2efcde9"
	hash, err := CalculateSHA256(filePath)
	if err != nil {
		t.Fatalf("failed to calculate hash: %v", err)
	}

	if hash != expectedHash {
		t.Errorf("expected hash %q, got %q", expectedHash, hash)
	}

	// FormatBytes checks
	if fmtB := FormatBytes(100); fmtB != "100.00 B" {
		t.Errorf("expected '100.00 B', got %q", fmtB)
	}
	if fmtKb := FormatBytes(2048); fmtKb != "2.00 kB" {
		t.Errorf("expected '2.00 kB', got %q", fmtKb)
	}
}

func TestCleanupEmptyDirectories(t *testing.T) {
	tempDir := t.TempDir()

	// Set download dir path internally
	if runtime.GOOS == "windows" {
		t.Setenv("APPDATA", tempDir)
		t.Setenv("USERPROFILE", tempDir)
	} else {
		t.Setenv("XDG_CONFIG_HOME", tempDir)
		t.Setenv("HOME", tempDir)
	}

	rootDownloads := config.GetDownloadDirectory()
	_ = os.MkdirAll(rootDownloads, 0755)

	// Build nested empty directory structure
	nestedDir := filepath.Join(rootDownloads, "origin", "project", "sub")
	err := os.MkdirAll(nestedDir, 0755)
	if err != nil {
		t.Fatalf("failed to create nested folders: %v", err)
	}

	// Run cleanup on nestedDir
	CleanupEmptyDirectories(nestedDir)

	// Nested folders should be pruned
	if _, err := os.Stat(filepath.Join(rootDownloads, "origin")); !os.IsNotExist(err) {
		t.Error("expected empty folders to be recursively deleted up to root downloads")
	}

	// Root downloads directory itself should NOT be deleted
	if _, err := os.Stat(rootDownloads); os.IsNotExist(err) {
		t.Error("expected root downloads directory to be retained")
	}
}

func TestDuplicateAndRenameFile(t *testing.T) {
	tempDir := t.TempDir()
	if runtime.GOOS == "windows" {
		t.Setenv("APPDATA", tempDir)
		t.Setenv("USERPROFILE", tempDir)
	} else {
		t.Setenv("XDG_CONFIG_HOME", tempDir)
		t.Setenv("HOME", tempDir)
	}

	rootDownloads := config.GetDownloadDirectory()
	_ = os.MkdirAll(rootDownloads, 0755)

	// Create a dummy file in base directory
	srcDir := filepath.Join(rootDownloads, "demo.org")
	_ = os.MkdirAll(srcDir, 0755)
	srcPath := filepath.Join(srcDir, "original.txt")
	_ = os.WriteFile(srcPath, []byte("original content"), 0644)

	source := db.DownloadModel{
		FileId:            999,
		FileName:          "original.txt",
		FilePath:          srcPath,
		FileSumOnDownload: "d577273ff885c3f84dadb8578bb413995738302476d0061e1b212f45ec77ea4e",
		FileSize:          "16 B",
		Origin:            "demo.org",
	}

	// 1. Valid duplicate
	newModel, err := DuplicateAndRenameFile(source, "copied.txt")
	if err != nil {
		t.Fatalf("failed to duplicate file: %v", err)
	}
	defer db.CloseDB() // ensure clean shutdown of DB connection

	if newModel.FileName != "copied.txt" {
		t.Errorf("expected copied.txt, got %s", newModel.FileName)
	}
	if _, err := os.Stat(newModel.FilePath); err != nil {
		t.Errorf("copied file does not exist: %v", err)
	}

	// 2. Traversal path duplicate (must fail)
	_, err = DuplicateAndRenameFile(source, "../traversal.txt")
	if err == nil {
		t.Error("expected error for traversal filename, got nil")
	}

	// 3. Invalid characters (must fail)
	_, err = DuplicateAndRenameFile(source, "invalid|char.txt")
	if err == nil {
		t.Error("expected error for invalid characters in filename, got nil")
	}
}

func TestScanFolderForNewFilesAndMonitorTrackedFiles(t *testing.T) {
	tempDir := t.TempDir()
	if runtime.GOOS == "windows" {
		t.Setenv("APPDATA", tempDir)
		t.Setenv("USERPROFILE", tempDir)
	} else {
		t.Setenv("XDG_CONFIG_HOME", tempDir)
		t.Setenv("HOME", tempDir)
	}

	rootDownloads := config.GetDownloadDirectory()
	_ = os.MkdirAll(rootDownloads, 0755)

	// Create an origin folder
	srcDir := filepath.Join(rootDownloads, "demo.org")
	_ = os.MkdirAll(srcDir, 0755)

	// Create first file and register in DB
	file1Path := filepath.Join(srcDir, "file1.txt")
	_ = os.WriteFile(file1Path, []byte("file1 content"), 0644)
	h1, _ := CalculateSHA256(file1Path)

	item1 := db.DownloadModel{
		FileId:                101,
		FileName:              "file1.txt",
		FilePath:              file1Path,
		FileSumOnDownload:     h1,
		FileSize:              "13 B",
		FileDownloadTimeStamp: time.Now(),
		Origin:                "demo.org",
	}
	_ = db.AppendDownload(item1)
	defer db.CloseDB()

	// 1. Test MonitorTrackedFiles when file is unmodified
	MonitorTrackedFiles()
	downloads, _ := db.LoadDownloads()
	if downloads[0].IsEdited {
		t.Error("expected file to not be marked as edited")
	}

	// Modify file1 content
	_ = os.WriteFile(file1Path, []byte("file1 content modified!"), 0644)
	MonitorTrackedFiles()
	downloads, _ = db.LoadDownloads()
	if !downloads[0].IsEdited {
		t.Error("expected file to be marked as edited after modification")
	}

	// 2. Test ScanFolderForNewFiles
	// Add an untracked file to the same origin folder
	file2Path := filepath.Join(srcDir, "file2.txt")
	_ = os.WriteFile(file2Path, []byte("file2 content"), 0644)

	newCount, missingCount, err := ScanFolderForNewFiles()
	if err != nil {
		t.Fatalf("ScanFolderForNewFiles failed: %v", err)
	}
	if newCount != 1 {
		t.Errorf("expected 1 new file, got %d", newCount)
	}
	if missingCount != 0 {
		t.Errorf("expected 0 missing files, got %d", missingCount)
	}

	// Verify that file2.txt is now tracked in DB
	downloads, _ = db.LoadDownloads()
	foundFile2 := false
	for _, dl := range downloads {
		if dl.FileName == "file2.txt" {
			foundFile2 = true
			if dl.Origin != "demo.org" {
				t.Errorf("expected origin 'demo.org', got %q", dl.Origin)
			}
			break
		}
	}
	if !foundFile2 {
		t.Error("expected file2.txt to be tracked after scanning")
	}

	// Remove file1 from disk and scan to verify missing count
	_ = os.Remove(file1Path)
	newCount, missingCount, err = ScanFolderForNewFiles()
	if err != nil {
		t.Fatalf("ScanFolderForNewFiles failed after deletion: %v", err)
	}
	if newCount != 0 || missingCount != 1 {
		t.Errorf("expected newCount=0 missingCount=1, got new=%d missing=%d", newCount, missingCount)
	}
}

func TestIsSafePathSymlinkEscape(t *testing.T) {
	tempDir := t.TempDir()
	sandbox := filepath.Join(tempDir, "sandbox")
	outside := filepath.Join(tempDir, "outside")
	if err := os.MkdirAll(sandbox, 0755); err != nil {
		t.Fatalf("mkdir sandbox: %v", err)
	}
	if err := os.MkdirAll(outside, 0755); err != nil {
		t.Fatalf("mkdir outside: %v", err)
	}

	outsideFile := filepath.Join(outside, "secret.txt")
	if err := os.WriteFile(outsideFile, []byte("secret"), 0644); err != nil {
		t.Fatalf("write outside file: %v", err)
	}

	symlinkSubdir := filepath.Join(sandbox, "escape-link")
	if err := os.Symlink(outside, symlinkSubdir); err != nil {
		t.Skipf("symlinks unsupported in environment: %v", err)
	}

	// Existing target accessed through symlink escaping sandbox must be rejected.
	if IsSafePath(filepath.Join(symlinkSubdir, "secret.txt"), sandbox) {
		t.Error("expected symlink escape to existing outside file to be rejected")
	}

	// Non-existent child path under symlinked subdir escaping sandbox must also be rejected.
	if IsSafePath(filepath.Join(symlinkSubdir, "nested", "nonexistent.txt"), sandbox) {
		t.Error("expected non-existent child under escaping symlink to be rejected")
	}

	// Valid symlink staying within sandbox should still be accepted.
	insideDir := filepath.Join(sandbox, "real-dir")
	if err := os.MkdirAll(insideDir, 0755); err != nil {
		t.Fatalf("mkdir real-dir: %v", err)
	}
	safeLink := filepath.Join(sandbox, "safe-link")
	if err := os.Symlink(insideDir, safeLink); err != nil {
		t.Fatalf("symlink safe-link: %v", err)
	}
	if !IsSafePath(filepath.Join(safeLink, "newfile.txt"), sandbox) {
		t.Error("expected non-existent child under in-sandbox symlink to be allowed")
	}
}

func TestMonitorTrackedFilesReturnAndCachePruning(t *testing.T) {
	tempDir := t.TempDir()
	if runtime.GOOS == "windows" {
		t.Setenv("APPDATA", tempDir)
		t.Setenv("USERPROFILE", tempDir)
	} else {
		t.Setenv("XDG_CONFIG_HOME", tempDir)
		t.Setenv("HOME", tempDir)
	}

	cacheLock.Lock()
	statCache = make(map[string]fileStatCache)
	cacheLock.Unlock()

	rootDownloads := config.GetDownloadDirectory()
	if err := os.MkdirAll(rootDownloads, 0755); err != nil {
		t.Fatalf("mkdir downloads: %v", err)
	}

	filePath := filepath.Join(rootDownloads, "demo.org", "tracked.txt")
	if err := os.MkdirAll(filepath.Dir(filePath), 0755); err != nil {
		t.Fatalf("mkdir origin: %v", err)
	}
	if err := os.WriteFile(filePath, []byte("initial"), 0644); err != nil {
		t.Fatalf("write file: %v", err)
	}
	sum, err := CalculateSHA256(filePath)
	if err != nil {
		t.Fatalf("sha256: %v", err)
	}

	if err := db.AppendDownload(db.DownloadModel{
		FileId:                1001,
		FileName:              "tracked.txt",
		FilePath:              filePath,
		FileSumOnDownload:     sum,
		FileSize:              FormatBytes(7),
		FileDownloadTimeStamp: time.Now(),
		Origin:                "demo.org",
	}); err != nil {
		t.Fatalf("append download: %v", err)
	}
	defer db.CloseDB()

	// Unchanged file -> returns false
	if changed := MonitorTrackedFiles(); changed {
		t.Error("expected MonitorTrackedFiles to return false when unchanged")
	}

	// Modified file -> returns true
	if err := os.WriteFile(filePath, []byte("modified content"), 0644); err != nil {
		t.Fatalf("modify file: %v", err)
	}
	if changed := MonitorTrackedFiles(); !changed {
		t.Error("expected MonitorTrackedFiles to return true when file is edited")
	}
	// Subsequent run with same modified content -> returns false
	if changed := MonitorTrackedFiles(); changed {
		t.Error("expected MonitorTrackedFiles to return false on second run without further changes")
	}

	// Stale statCache entry should be pruned when no longer in DB
	stalePath := filepath.Join(rootDownloads, "demo.org", "stale.txt")
	cacheLock.Lock()
	statCache[stalePath] = fileStatCache{size: 10, modTime: time.Now(), hash: "deadbeef"}
	cacheLock.Unlock()

	_ = MonitorTrackedFiles()

	cacheLock.Lock()
	_, staleExists := statCache[stalePath]
	_, activeExists := statCache[filePath]
	cacheLock.Unlock()
	if staleExists {
		t.Error("expected stale statCache entry to be pruned")
	}
	if !activeExists {
		t.Error("expected active statCache entry to remain")
	}

	// Unreadable file (when not root) should not panic
	if runtime.GOOS != "windows" && os.Geteuid() != 0 {
		unreadable := filepath.Join(rootDownloads, "demo.org", "unreadable.txt")
		if err := os.WriteFile(unreadable, []byte("secret"), 0644); err != nil {
			t.Fatalf("write unreadable: %v", err)
		}
		if err := os.Chmod(unreadable, 0000); err != nil {
			t.Fatalf("chmod: %v", err)
		}
		defer os.Chmod(unreadable, 0644)
		_ = db.AppendDownload(db.DownloadModel{
			FileId:                1002,
			FileName:              "unreadable.txt",
			FilePath:              unreadable,
			FileSumOnDownload:     "abc",
			FileDownloadTimeStamp: time.Now(),
			Origin:                "demo.org",
		})
		_ = MonitorTrackedFiles()
	}

	// Missing edited file -> returns true and clears IsEdited without panicking
	if err := os.Remove(filePath); err != nil {
		t.Fatalf("remove file: %v", err)
	}
	if changed := MonitorTrackedFiles(); !changed {
		t.Error("expected MonitorTrackedFiles to return true when missing edited file resets IsEdited")
	}
	item, found, err := db.GetDownloadByID(1001)
	if err != nil || !found {
		t.Fatalf("get download 1001: found=%t err=%v", found, err)
	}
	if item.IsEdited {
		t.Error("expected IsEdited to be cleared for missing file")
	}
}

func TestScanFolderSkipsBackupFiles(t *testing.T) {
	tempDir := t.TempDir()
	if runtime.GOOS == "windows" {
		t.Setenv("APPDATA", tempDir)
		t.Setenv("USERPROFILE", tempDir)
	} else {
		t.Setenv("XDG_CONFIG_HOME", tempDir)
		t.Setenv("HOME", tempDir)
	}

	rootDownloads := config.GetDownloadDirectory()
	originDir := filepath.Join(rootDownloads, "demo.org")
	if err := os.MkdirAll(originDir, 0755); err != nil {
		t.Fatalf("mkdir origin: %v", err)
	}

	trackedPath := filepath.Join(originDir, "data.dx")
	if err := os.WriteFile(trackedPath, []byte("data"), 0644); err != nil {
		t.Fatalf("write data.dx: %v", err)
	}
	sum, _ := CalculateSHA256(trackedPath)

	if err := db.AppendDownload(db.DownloadModel{
		FileId:                2001,
		FileName:              "data.dx",
		FilePath:              trackedPath,
		FileSumOnDownload:     sum,
		FileSize:              FormatBytes(4),
		FileDownloadTimeStamp: time.Now(),
		Origin:                "demo.org",
	}); err != nil {
		t.Fatalf("append download: %v", err)
	}
	defer db.CloseDB()

	// Create editor backup file ending in ~
	backupPath := filepath.Join(originDir, "data.dx~")
	if err := os.WriteFile(backupPath, []byte("backup"), 0644); err != nil {
		t.Fatalf("write backup: %v", err)
	}

	newCount, missingCount, err := ScanFolderForNewFiles()
	if err != nil {
		t.Fatalf("ScanFolderForNewFiles failed: %v", err)
	}
	if newCount != 0 || missingCount != 0 {
		t.Errorf("expected 0 new and 0 missing (backup file skipped), got new=%d missing=%d", newCount, missingCount)
	}
}

func TestPruneMissingDownloads(t *testing.T) {
	tempDir := t.TempDir()
	if runtime.GOOS == "windows" {
		t.Setenv("APPDATA", tempDir)
		t.Setenv("USERPROFILE", tempDir)
	} else {
		t.Setenv("XDG_CONFIG_HOME", tempDir)
		t.Setenv("HOME", tempDir)
	}

	rootDownloads := config.GetDownloadDirectory()
	existingDir := filepath.Join(rootDownloads, "demo.org")
	nestedMissingDir := filepath.Join(rootDownloads, "demo.org", "project", "sub")
	if err := os.MkdirAll(existingDir, 0755); err != nil {
		t.Fatalf("mkdir existing: %v", err)
	}
	if err := os.MkdirAll(nestedMissingDir, 0755); err != nil {
		t.Fatalf("mkdir missing: %v", err)
	}

	presentPath := filepath.Join(existingDir, "present.txt")
	if err := os.WriteFile(presentPath, []byte("present"), 0644); err != nil {
		t.Fatalf("write present.txt: %v", err)
	}
	missingPath := filepath.Join(nestedMissingDir, "gone.txt")

	if err := db.AppendDownload(db.DownloadModel{
		FileId:                3001,
		FileName:              "present.txt",
		FilePath:              presentPath,
		FileSumOnDownload:     "sum1",
		FileDownloadTimeStamp: time.Now(),
		Origin:                "demo.org",
	}); err != nil {
		t.Fatalf("append present: %v", err)
	}
	if err := db.AppendDownload(db.DownloadModel{
		FileId:                3002,
		FileName:              "gone.txt",
		FilePath:              missingPath,
		FileSumOnDownload:     "sum2",
		FileDownloadTimeStamp: time.Now(),
		Origin:                "demo.org",
		Path:                  "project/sub",
	}); err != nil {
		t.Fatalf("append missing: %v", err)
	}
	defer db.CloseDB()

	cacheLock.Lock()
	statCache[missingPath] = fileStatCache{size: 4, modTime: time.Now(), hash: "sum2"}
	cacheLock.Unlock()

	pruned, err := PruneMissingDownloads()
	if err != nil {
		t.Fatalf("PruneMissingDownloads failed: %v", err)
	}
	if pruned != 1 {
		t.Fatalf("expected 1 pruned record, got %d", pruned)
	}

	remaining, err := db.LoadDownloads()
	if err != nil {
		t.Fatalf("LoadDownloads failed: %v", err)
	}
	if len(remaining) != 1 || remaining[0].FileId != 3001 {
		t.Fatalf("expected only FileId 3001 to remain, got %+v", remaining)
	}

	if _, err := os.Stat(filepath.Join(rootDownloads, "demo.org", "project")); !os.IsNotExist(err) {
		t.Error("expected empty nested folder for missing file to be removed")
	}
	if _, err := os.Stat(rootDownloads); err != nil {
		t.Errorf("expected download root to remain: %v", err)
	}

	cacheLock.Lock()
	_, cachedStillPresent := statCache[missingPath]
	cacheLock.Unlock()
	if cachedStillPresent {
		t.Error("expected missing path to be evicted from statCache")
	}
}

func TestCreateUniqueFileNonExistError(t *testing.T) {
	missingDir := filepath.Join(t.TempDir(), "does-not-exist")
	f, path, err := createUniqueFile(missingDir, "test.txt")
	if err == nil {
		if f != nil {
			_ = f.Close()
		}
		t.Fatalf("expected immediate error for missing directory, got path %q", path)
	}
}
