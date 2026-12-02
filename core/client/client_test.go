package client

import (
	"bytes"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
)

func TestParseUrl(t *testing.T) {
	validCases := []struct {
		name     string
		input    string
		expected string
	}{
		{
			name:     "chemotion scheme query param",
			input:    "chemotion://?url=https%3A%2F%2Fdemo.chemotion.net%2Fapi%2Fv1%2Fdownloads%2Ftoken123&path=project%2F45%2Factions",
			expected: "https://demo.chemotion.net/api/v1/downloads/token123",
		},
		{
			name:     "preserves encoded plus and space in inner url",
			input:    "chemotion://?url=https%3A%2F%2Fdemo.chemotion.net%2Fapi%2Fv1%2Fdownloads%2Ftok%3Fa%3D1%2B2%26b%3Dhello%2520world",
			expected: "https://demo.chemotion.net/api/v1/downloads/tok?a=1+2&b=hello%20world",
		},
		{
			name:     "direct https url",
			input:    "https://demo.chemotion.net/api/v1/downloads/token123",
			expected: "https://demo.chemotion.net/api/v1/downloads/token123",
		},
		{
			name:     "direct http url",
			input:    "http://localhost:3000/api/v1/downloads/token123",
			expected: "http://localhost:3000/api/v1/downloads/token123",
		},
	}

	for _, tc := range validCases {
		t.Run(tc.name, func(t *testing.T) {
			decoded, err := ParseUrl(tc.input)
			if err != nil {
				t.Fatalf("failed to parse url %q: %v", tc.input, err)
			}
			if decoded != tc.expected {
				t.Errorf("expected %q, got %q", tc.expected, decoded)
			}
		})
	}

	invalidCases := []struct {
		name  string
		input string
	}{
		{"missing query param", "chemotion://?path=project%2F45"},
		{"file scheme", "file:///etc/passwd"},
		{"javascript scheme", "javascript:alert(1)"},
		{"empty host", "https:///api/v1/downloads/token"},
		{"chemotion wrapping file scheme", "chemotion://?url=file%3A%2F%2F%2Fetc%2Fpasswd"},
		{"empty input", ""},
	}

	for _, tc := range invalidCases {
		t.Run(tc.name, func(t *testing.T) {
			if got, err := ParseUrl(tc.input); err == nil {
				t.Errorf("expected error for %q, got %q", tc.input, got)
			}
		})
	}
}

func TestSanitizeHostForPath(t *testing.T) {
	cases := []struct {
		input    string
		expected string
	}{
		{"localhost:3000", "localhost_3000"},
		{"demo.chemotion.net", "demo.chemotion.net"},
		{"  demo.chemotion.net  ", "demo.chemotion.net"},
		{"..", "Unknown"},
		{".", "Unknown"},
		{"", "Unknown"},
		{"   ", "Unknown"},
		{"host/with\\bad:chars<>|?*\x00\x7f", "host_with_bad_chars"},
	}

	for _, tc := range cases {
		if got := SanitizeHostForPath(tc.input); got != tc.expected {
			t.Errorf("SanitizeHostForPath(%q) = %q, want %q", tc.input, got, tc.expected)
		}
	}
}

func TestExtractAuthToken(t *testing.T) {
	cases := []struct {
		url      string
		expected string
	}{
		{"https://host.net/api/v1/downloads/mytoken", "mytoken"},
		{"https://host.net/mytoken", "mytoken"},
		{"invalidurl", ""},
		{"https://host.net/", ""},
	}

	for _, tc := range cases {
		tok := ExtractAuthToken(tc.url)
		if tok != tc.expected {
			t.Errorf("for url %q, expected token %q, got %q", tc.url, tc.expected, tok)
		}
	}
}

func TestExtractOriginHost(t *testing.T) {
	cases := []struct {
		url      string
		expected string
	}{
		{"https://demo.chemotion.net/api/v1/downloads/token", "demo.chemotion.net"},
		{"http://localhost:3000/api", "localhost:3000"},
		{"chemotion://?url=https%3A%2F%2Fanother.host%2Fapi%2Ftoken", "another.host"},
		{"", "Unknown"},
	}

	for _, tc := range cases {
		host := ExtractOriginHost(tc.url)
		if host != tc.expected {
			t.Errorf("for url %q, expected host %q, got %q", tc.url, tc.expected, host)
		}
	}
}

func TestDecodeTokenExpiration(t *testing.T) {
	// Header: {"alg":"HS256","typ":"JWT"} -> eyJhbGciOiJIUzI1NiIsInR5cCI6IkpXVCJ9
	// Payload: {"exp":1781986400} -> eyJleHAiOjE3ODE5ODY0MDB9
	// Sig: 12345 -> MTIzNDU
	validToken := "eyJhbGciOiJIUzI1NiIsInR5cCI6IkpXVCJ9.eyJleHAiOjE3ODE5ODY0MDB9.MTIzNDU"

	exp := DecodeTokenExpiration(validToken)
	if exp != 1781986400 {
		t.Errorf("expected exp 1781986400, got %d", exp)
	}

	// Invalid format
	if DecodeTokenExpiration("invalid-format") != 0 {
		t.Error("expected 0 for malformed token structure")
	}

	// Malformed base64 segment
	if DecodeTokenExpiration("header.invalid%base64.signature") != 0 {
		t.Error("expected 0 for malformed base64 segment")
	}
}

func TestDownloadAndUploadFile(t *testing.T) {
	// Start local test server
	var receivedUpload bool
	var uploadFileName string
	var uploadFieldAttachmentName string

	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == "GET" {
			w.Header().Set("Content-Disposition", `attachment; filename="server_file.txt"`)
			w.Header().Set("Content-Length", "12")
			_, _ = w.Write([]byte("server hello"))
			return
		}
		if r.Method == "POST" {
			receivedUpload = true
			// Parse multipart form
			err := r.ParseMultipartForm(10 << 20)
			if err != nil {
				http.Error(w, err.Error(), http.StatusBadRequest)
				return
			}
			file, header, err := r.FormFile("file")
			if err == nil {
				uploadFileName = header.Filename
				file.Close()
			}
			uploadFieldAttachmentName = r.FormValue("attachmentName")
			w.WriteHeader(http.StatusOK)
			return
		}
	}))
	defer ts.Close()

	// Download test
	tempDir := t.TempDir()
	destPath := filepath.Join(tempDir, "initial_name.bin")

	var progressCalled bool
	var finalBytesRead int64
	cb := func(bytesRead int64, totalBytes int64, percentage float64) {
		progressCalled = true
		finalBytesRead = bytesRead
	}

	finalPath, err := DownloadFile(ts.URL, destPath, cb)
	if err != nil {
		t.Fatalf("DownloadFile failed: %v", err)
	}

	if filepath.Base(finalPath) != "server_file.txt" {
		t.Errorf("expected final filename 'server_file.txt', got %q", filepath.Base(finalPath))
	}

	content, err := os.ReadFile(finalPath)
	if err != nil {
		t.Fatalf("failed to read downloaded file: %v", err)
	}
	if string(content) != "server hello" {
		t.Errorf("expected content 'server hello', got %q", string(content))
	}
	if !progressCalled {
		t.Error("expected download progress callback to be called")
	}
	if finalBytesRead != 12 {
		t.Errorf("expected 12 bytes read, got %d", finalBytesRead)
	}

	// Test name collision handling
	collisionPath, err := DownloadFile(ts.URL, destPath, nil)
	if err != nil {
		t.Fatalf("collision download failed: %v", err)
	}
	if filepath.Base(collisionPath) != "server_file-1.txt" {
		t.Errorf("expected collision filename 'server_file-1.txt', got %q", filepath.Base(collisionPath))
	}

	// Upload test
	var uploadProgressCalled bool
	uploadCb := func(bytesRead int64, totalBytes int64, percentage float64) {
		uploadProgressCalled = true
	}

	err = UploadFile(ts.URL, finalPath, uploadCb)
	if err != nil {
		t.Fatalf("UploadFile failed: %v", err)
	}

	if !receivedUpload {
		t.Error("server did not receive upload request")
	}
	if uploadFileName != "server_file.txt" {
		t.Errorf("expected uploaded filename 'server_file.txt', got %q", uploadFileName)
	}
	if uploadFieldAttachmentName != "server_file.txt" {
		t.Errorf("expected attachmentName field 'server_file.txt', got %q", uploadFieldAttachmentName)
	}
	if !uploadProgressCalled {
		t.Error("expected upload progress callback to be called")
	}
}

func TestDownloadFileBadStatus(t *testing.T) {
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "gone", http.StatusNotFound)
	}))
	defer ts.Close()

	_, err := DownloadFile(ts.URL, filepath.Join(t.TempDir(), "x.bin"), nil)
	if err == nil {
		t.Error("expected error on non-200 download status")
	}
}

func TestDownloadFileConnectionError(t *testing.T) {
	// Nothing is listening on this address; Get should fail.
	_, err := DownloadFile("http://127.0.0.1:1/never", filepath.Join(t.TempDir(), "x.bin"), nil)
	if err == nil {
		t.Error("expected error when the server is unreachable")
	}
}

func TestUploadFileErrors(t *testing.T) {
	// 1. Missing local file.
	if err := UploadFile("http://127.0.0.1:1/up", filepath.Join(t.TempDir(), "missing.txt"), nil); err == nil {
		t.Error("expected error uploading a non-existent file")
	}

	// 2. Server rejects with non-2xx.
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "denied", http.StatusForbidden)
	}))
	defer ts.Close()

	tmp := filepath.Join(t.TempDir(), "up.txt")
	if err := os.WriteFile(tmp, []byte("data"), 0644); err != nil {
		t.Fatal(err)
	}
	if err := UploadFile(ts.URL, tmp, nil); err == nil {
		t.Error("expected error on non-2xx upload status")
	}
}

// TestDownloadFileRejectsTraversalFilename ensures a malicious server cannot use a
// Content-Disposition filename containing path traversal to write outside destDir.
func TestDownloadFileRejectsTraversalFilename(t *testing.T) {
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Disposition", `attachment; filename="../../../../evil.txt"`)
		_, _ = w.Write([]byte("pwned"))
	}))
	defer ts.Close()

	tempDir := t.TempDir()
	destDir := filepath.Join(tempDir, "sandbox")
	destPath := filepath.Join(destDir, "placeholder.bin")

	finalPath, err := DownloadFile(ts.URL, destPath, nil)
	if err != nil {
		t.Fatalf("DownloadFile failed: %v", err)
	}

	// The traversal must be stripped: the file lands inside destDir, not above it.
	if filepath.Dir(finalPath) != destDir {
		t.Errorf("file escaped sandbox: got dir %q, want %q", filepath.Dir(finalPath), destDir)
	}
	if filepath.Base(finalPath) != "evil.txt" {
		t.Errorf("expected sanitized filename 'evil.txt', got %q", filepath.Base(finalPath))
	}
	if _, err := os.Stat(filepath.Join(tempDir, "evil.txt")); err == nil {
		t.Error("file was written outside the destination directory")
	}
}

func TestDownloadFileContentDispositionVariants(t *testing.T) {
	t.Run("multi-parameter Content-Disposition", func(t *testing.T) {
		ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Disposition", `attachment; filename="report.pdf"; filename*=UTF-8''report.pdf`)
			_, _ = w.Write([]byte("pdf-bytes"))
		}))
		defer ts.Close()

		destDir := t.TempDir()
		finalPath, err := DownloadFile(ts.URL, filepath.Join(destDir, "fallback.bin"), nil)
		if err != nil {
			t.Fatalf("DownloadFile failed: %v", err)
		}
		if filepath.Base(finalPath) != "report.pdf" {
			t.Errorf("expected 'report.pdf', got %q", filepath.Base(finalPath))
		}
	})

	t.Run("backslash traversal", func(t *testing.T) {
		ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Disposition", `attachment; filename="..\..\evil.txt"`)
			_, _ = w.Write([]byte("data"))
		}))
		defer ts.Close()

		tempDir := t.TempDir()
		destDir := filepath.Join(tempDir, "sandbox")
		finalPath, err := DownloadFile(ts.URL, filepath.Join(destDir, "fallback.bin"), nil)
		if err != nil {
			t.Fatalf("DownloadFile failed: %v", err)
		}
		if filepath.Dir(finalPath) != destDir {
			t.Errorf("file escaped sandbox: got dir %q, want %q", filepath.Dir(finalPath), destDir)
		}
		if filepath.Base(finalPath) != "evil.txt" {
			t.Errorf("expected 'evil.txt', got %q", filepath.Base(finalPath))
		}
	})

	t.Run("unquoted ELN filename with spaces and parentheses", func(t *testing.T) {
		ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Disposition", "attachment; filename=NMR spectrum (1).dx")
			_, _ = w.Write([]byte("jcamp-dx"))
		}))
		defer ts.Close()

		destDir := t.TempDir()
		finalPath, err := DownloadFile(ts.URL, filepath.Join(destDir, "fallback.bin"), nil)
		if err != nil {
			t.Fatalf("DownloadFile failed: %v", err)
		}
		if filepath.Base(finalPath) != "NMR spectrum (1).dx" {
			t.Errorf("expected 'NMR spectrum (1).dx', got %q", filepath.Base(finalPath))
		}
	})

	t.Run("unquoted filename with traversal is sanitized", func(t *testing.T) {
		ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Disposition", `attachment; filename=../../sample [final].mol; size=4`)
			_, _ = w.Write([]byte("mol"))
		}))
		defer ts.Close()

		destDir := filepath.Join(t.TempDir(), "sandbox")
		finalPath, err := DownloadFile(ts.URL, filepath.Join(destDir, "fallback.bin"), nil)
		if err != nil {
			t.Fatalf("DownloadFile failed: %v", err)
		}
		if filepath.Dir(finalPath) != destDir {
			t.Errorf("file escaped sandbox: got dir %q, want %q", filepath.Dir(finalPath), destDir)
		}
		if filepath.Base(finalPath) != "sample [final].mol" {
			t.Errorf("expected 'sample [final].mol', got %q", filepath.Base(finalPath))
		}
	})

	t.Run("removes partial file on stream error", func(t *testing.T) {
		ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Length", "100")
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte("short"))
			// Close connection abruptly before Content-Length is satisfied.
			if hj, ok := w.(http.Hijacker); ok {
				if conn, _, err := hj.Hijack(); err == nil {
					_ = conn.Close()
				}
			}
		}))
		defer ts.Close()

		destDir := t.TempDir()
		destPath := filepath.Join(destDir, "partial.bin")
		if _, err := DownloadFile(ts.URL, destPath, nil); err == nil {
			t.Fatal("expected error for truncated response")
		}
		entries, err := os.ReadDir(destDir)
		if err != nil {
			t.Fatal(err)
		}
		if len(entries) != 0 {
			t.Errorf("expected partial file to be removed, found %d entries", len(entries))
		}
	})
}

func TestUploadFileStreamingAndProgress(t *testing.T) {
	payload := bytes.Repeat([]byte("A"), 128*1024)
	tmp := filepath.Join(t.TempDir(), "large.bin")
	if err := os.WriteFile(tmp, payload, 0644); err != nil {
		t.Fatal(err)
	}

	var received []byte
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if err := r.ParseMultipartForm(1 << 20); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		f, _, err := r.FormFile("file")
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		defer f.Close()
		received, err = io.ReadAll(f)
		if err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		w.WriteHeader(http.StatusOK)
	}))
	defer ts.Close()

	var lastRead, lastTotal int64
	var lastPct float64
	var prevRead int64 = -1
	err := UploadFile(ts.URL, tmp, func(bytesRead, totalBytes int64, percentage float64) {
		if bytesRead < prevRead {
			t.Errorf("progress went backwards: %d < %d", bytesRead, prevRead)
		}
		prevRead = bytesRead
		lastRead = bytesRead
		lastTotal = totalBytes
		lastPct = percentage
	})
	if err != nil {
		t.Fatalf("UploadFile failed: %v", err)
	}
	if !bytes.Equal(received, payload) {
		t.Errorf("uploaded payload mismatch: got %d bytes, want %d bytes", len(received), len(payload))
	}
	if lastRead != int64(len(payload)) || lastTotal != int64(len(payload)) || lastPct != 100 {
		t.Errorf("unexpected final progress: read=%d total=%d pct=%v", lastRead, lastTotal, lastPct)
	}

	// Verify early server rejection without reading body does not hang or race.
	rejectTS := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusRequestEntityTooLarge)
	}))
	defer rejectTS.Close()

	if err := UploadFile(rejectTS.URL, tmp, nil); err == nil {
		t.Error("expected error on 413 status")
	}
}

func TestCreateUniqueFile(t *testing.T) {
	dir := t.TempDir()

	// Sequential creations with same name produce sample.txt, sample-1.txt, sample-2.txt.
	var createdPaths []string
	for i := 0; i < 3; i++ {
		f, p, err := createUniqueFile(dir, "sample.txt")
		if err != nil {
			t.Fatalf("createUniqueFile #%d failed: %v", i, err)
		}
		_ = f.Close()
		createdPaths = append(createdPaths, filepath.Base(p))
	}
	want := []string{"sample.txt", "sample-1.txt", "sample-2.txt"}
	for i := range want {
		if createdPaths[i] != want[i] {
			t.Errorf("created[%d] = %q, want %q", i, createdPaths[i], want[i])
		}
	}

	// Non-ErrExist error (e.g. missing parent directory) returns immediately.
	missingDir := filepath.Join(dir, "nonexistent")
	f, p, err := createUniqueFile(missingDir, "sample.txt")
	if err == nil {
		if f != nil {
			_ = f.Close()
		}
		t.Fatalf("expected immediate error for missing dir, got path %q", p)
	}
}
