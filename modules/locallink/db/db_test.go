package db

import (
	"encoding/json"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"
)

func setupTestDB(t *testing.T) string {
	t.Helper()
	_ = CloseDB()
	tempDir := t.TempDir()
	if runtime.GOOS == "windows" {
		t.Setenv("APPDATA", tempDir)
		t.Setenv("USERPROFILE", tempDir)
	} else {
		t.Setenv("XDG_CONFIG_HOME", tempDir)
		t.Setenv("HOME", tempDir)
	}
	t.Cleanup(func() {
		_ = CloseDB()
	})
	return tempDir
}

func sampleDownload(id float64, name string, tempDir string) DownloadModel {
	return DownloadModel{
		FileId:                id,
		FileName:              name,
		OriginalFileName:      name,
		FilePath:              filepath.Join(tempDir, name),
		FileSumOnDownload:     "abcde12345",
		FileSize:              "10 kB",
		FileDownloadTimeStamp: time.Now().UTC().Truncate(time.Nanosecond),
		IsEdited:              false,
		IsCreated:             false,
		Exp:                   time.Now().Add(1 * time.Hour).Unix(),
		Origin:                "demo.org",
		Path:                  "/files/" + name,
		Token:                 "secret-token",
		SourceUrl:             "https://demo.org/files/" + name + "?token=secret",
		IsKept:                false,
	}
}

func TestDbLoadSave(t *testing.T) {
	tempDir := setupTestDB(t)

	// 1. Initial database should be empty list
	list, err := LoadDownloads()
	if err != nil {
		t.Fatalf("failed to load empty downloads: %v", err)
	}
	if len(list) != 0 {
		t.Errorf("expected empty list, got %d items", len(list))
	}

	// 2. Append item
	item := sampleDownload(12345.0, "test.json", tempDir)

	err = AppendDownload(item)
	if err != nil {
		t.Fatalf("failed to append download item: %v", err)
	}

	// 3. Load again and verify
	loaded, err := LoadDownloads()
	if err != nil {
		t.Fatalf("failed to load downloads: %v", err)
	}
	if len(loaded) != 1 {
		t.Fatalf("expected 1 item, got %d", len(loaded))
	}

	if loaded[0].FileId != item.FileId || loaded[0].FileName != item.FileName {
		t.Errorf("expected FileId %f and name %q, got %f and %q",
			item.FileId, item.FileName, loaded[0].FileId, loaded[0].FileName)
	}
	if !loaded[0].FileDownloadTimeStamp.Equal(item.FileDownloadTimeStamp) {
		t.Errorf("expected timestamp %v, got %v", item.FileDownloadTimeStamp, loaded[0].FileDownloadTimeStamp)
	}

	// 4. Save entire list directly
	loaded[0].IsEdited = true
	err = SaveDownloads(loaded)
	if err != nil {
		t.Fatalf("failed to save downloads directly: %v", err)
	}

	// Verify update
	relLoaded, _ := LoadDownloads()
	if !relLoaded[0].IsEdited {
		t.Error("expected IsEdited to be true after save")
	}
}

func TestNewFileID(t *testing.T) {
	seen := make(map[float64]struct{}, 1000)
	for i := 0; i < 1000; i++ {
		id := NewFileID()
		if id < float64(minFileID) || id > float64(maxFileID) {
			t.Fatalf("NewFileID() out of range [%d, %d]: %v", minFileID, maxFileID, id)
		}
		if id != float64(int64(id)) {
			t.Fatalf("NewFileID() is not an exact integer: %v", id)
		}
		if _, exists := seen[id]; exists {
			t.Fatalf("duplicate NewFileID() generated: %v", id)
		}
		seen[id] = struct{}{}
	}
}

func TestDownloadModelJSONOmitsCredentials(t *testing.T) {
	item := DownloadModel{
		FileId:    1234567,
		FileName:  "mol.cdx",
		Origin:    "https://example.org",
		Path:      "/api/files/1",
		Token:     "super-secret-jwt",
		SourceUrl: "https://example.org/upload?token=super-secret-jwt",
	}

	data, err := json.Marshal(item)
	if err != nil {
		t.Fatalf("json.Marshal failed: %v", err)
	}
	raw := string(data)
	if strings.Contains(raw, "Token") || strings.Contains(raw, "super-secret-jwt") {
		t.Errorf("JSON output must omit Token, got: %s", raw)
	}
	if strings.Contains(raw, "SourceUrl") || strings.Contains(raw, "https://example.org/upload") {
		t.Errorf("JSON output must omit SourceUrl, got: %s", raw)
	}

	var decoded map[string]any
	if err := json.Unmarshal(data, &decoded); err != nil {
		t.Fatalf("json.Unmarshal failed: %v", err)
	}
	if _, ok := decoded["Token"]; ok {
		t.Errorf("expected Token key to be absent in %v", decoded)
	}
	if _, ok := decoded["SourceUrl"]; ok {
		t.Errorf("expected SourceUrl key to be absent in %v", decoded)
	}
}

func TestGetDownloadByIDAndMutations(t *testing.T) {
	tempDir := setupTestDB(t)

	item := sampleDownload(NewFileID(), "sample.mol", tempDir)
	if err := AppendDownload(item); err != nil {
		t.Fatalf("AppendDownload failed: %v", err)
	}

	// Found
	got, found, err := GetDownloadByID(item.FileId)
	if err != nil {
		t.Fatalf("GetDownloadByID failed: %v", err)
	}
	if !found {
		t.Fatal("expected item to be found")
	}
	if got.FileName != item.FileName || got.Token != item.Token || got.SourceUrl != item.SourceUrl {
		t.Errorf("unexpected retrieved item: %+v", got)
	}

	// Not found
	_, found, err = GetDownloadByID(999999999)
	if err != nil {
		t.Fatalf("GetDownloadByID for missing ID failed: %v", err)
	}
	if found {
		t.Error("expected missing ID not to be found")
	}

	// UpdateEditStatus
	if err := UpdateEditStatus(item.FileId, true, "42 kB"); err != nil {
		t.Fatalf("UpdateEditStatus failed: %v", err)
	}
	got, found, err = GetDownloadByID(item.FileId)
	if err != nil || !found {
		t.Fatalf("GetDownloadByID after UpdateEditStatus failed: found=%v err=%v", found, err)
	}
	if !got.IsEdited || got.FileSize != "42 kB" {
		t.Errorf("expected IsEdited=true and FileSize='42 kB', got IsEdited=%v FileSize=%q", got.IsEdited, got.FileSize)
	}

	// MarkKept
	if err := MarkKept(item.FileId); err != nil {
		t.Fatalf("MarkKept failed: %v", err)
	}
	got, found, err = GetDownloadByID(item.FileId)
	if err != nil || !found {
		t.Fatalf("GetDownloadByID after MarkKept failed: found=%v err=%v", found, err)
	}
	if got.IsEdited || !got.IsKept {
		t.Errorf("expected IsEdited=false and IsKept=true, got IsEdited=%v IsKept=%v", got.IsEdited, got.IsKept)
	}
}

func TestDeleteAndClearDownloads(t *testing.T) {
	tempDir := setupTestDB(t)

	d1 := sampleDownload(NewFileID(), "one.cdx", tempDir)
	d2 := sampleDownload(NewFileID(), "two.cdx", tempDir)
	d3 := sampleDownload(NewFileID(), "three.cdx", tempDir)
	d4 := sampleDownload(NewFileID(), "four.cdx", tempDir)

	for _, d := range []DownloadModel{d1, d2, d3, d4} {
		if err := AppendDownload(d); err != nil {
			t.Fatalf("AppendDownload(%s) failed: %v", d.FileName, err)
		}
	}

	// DeleteDownload (found)
	deleted, found, err := DeleteDownload(d1.FileId)
	if err != nil {
		t.Fatalf("DeleteDownload failed: %v", err)
	}
	if !found || deleted.FileId != d1.FileId {
		t.Fatalf("expected deleted item %v, got found=%v item=%+v", d1.FileId, found, deleted)
	}

	// DeleteDownload (not found)
	_, found, err = DeleteDownload(d1.FileId)
	if err != nil {
		t.Fatalf("DeleteDownload for deleted ID failed: %v", err)
	}
	if found {
		t.Error("expected already-deleted ID not to be found")
	}

	// DeleteDownloadsByIDs (empty slice is a no-op)
	if err := DeleteDownloadsByIDs(nil); err != nil {
		t.Fatalf("DeleteDownloadsByIDs(nil) failed: %v", err)
	}

	// DeleteDownloadsByIDs (two items)
	if err := DeleteDownloadsByIDs([]float64{d2.FileId, d3.FileId}); err != nil {
		t.Fatalf("DeleteDownloadsByIDs failed: %v", err)
	}

	remaining, err := LoadDownloads()
	if err != nil {
		t.Fatalf("LoadDownloads failed: %v", err)
	}
	if len(remaining) != 1 || remaining[0].FileId != d4.FileId {
		t.Fatalf("expected only %v remaining, got %+v", d4.FileId, remaining)
	}

	// ClearDownloads
	if err := ClearDownloads(); err != nil {
		t.Fatalf("ClearDownloads failed: %v", err)
	}
	remaining, err = LoadDownloads()
	if err != nil {
		t.Fatalf("LoadDownloads after ClearDownloads failed: %v", err)
	}
	if len(remaining) != 0 {
		t.Errorf("expected 0 remaining downloads after ClearDownloads, got %d", len(remaining))
	}
}

func TestConcurrentCloseAndLoadNoPanic(t *testing.T) {
	tempDir := setupTestDB(t)
	if err := AppendDownload(sampleDownload(NewFileID(), "concurrent.cdx", tempDir)); err != nil {
		t.Fatalf("AppendDownload failed: %v", err)
	}

	var wg sync.WaitGroup
	for i := 0; i < 6; i++ {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			for iter := 0; iter < 15; iter++ {
				if idx%2 == 0 {
					_, _ = LoadDownloads()
				} else {
					_ = CloseDB()
				}
			}
		}(i)
	}
	wg.Wait()
}
