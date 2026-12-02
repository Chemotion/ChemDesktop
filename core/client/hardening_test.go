package client

import (
	"bytes"
	"crypto/x509"
	"encoding/pem"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestResolveCertPathPriority(t *testing.T) {
	tmp := t.TempDir()
	exeDir := filepath.Join(tmp, "bin")
	appDir := filepath.Join(tmp, "appdata")
	if err := os.MkdirAll(exeDir, 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(appDir, 0755); err != nil {
		t.Fatal(err)
	}

	abs := filepath.Join(tmp, "explicit.pem")
	if got := ResolveCertPath(abs, exeDir, appDir); got != abs {
		t.Fatalf("expected absolute path %q unchanged, got %q", abs, got)
	}
	if got := ResolveCertPath("", exeDir, appDir); got != "" {
		t.Fatalf("expected empty path, got %q", got)
	}

	// Present in both exeDir and appDataDir: exeDir wins.
	exeCA := filepath.Join(exeDir, "ca.pem")
	appCA := filepath.Join(appDir, "ca.pem")
	_ = os.WriteFile(exeCA, []byte("exe"), 0600)
	_ = os.WriteFile(appCA, []byte("app"), 0600)
	if got := ResolveCertPath("ca.pem", exeDir, appDir); got != exeCA {
		t.Fatalf("expected exeDir cert %q, got %q", exeCA, got)
	}

	// Only in appDataDir: appDataDir wins.
	_ = os.Remove(exeCA)
	if got := ResolveCertPath("ca.pem", exeDir, appDir); got != appCA {
		t.Fatalf("expected appDataDir cert %q, got %q", appCA, got)
	}

	// Absent everywhere: falls back to original relative string.
	if got := ResolveCertPath("other.pem", exeDir, appDir); got != "other.pem" {
		t.Fatalf("expected fallback 'other.pem', got %q", got)
	}
}

func TestBuildTLSConfigAndConfigureTLSWithCustomCA(t *testing.T) {
	ts := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Disposition", `attachment; filename="tls-test.dx"`)
		_, _ = w.Write([]byte("spectrum-bytes"))
	}))
	defer ts.Close()

	t.Cleanup(func() {
		ConfigureTLS("")
	})

	destDir := t.TempDir()

	// Without the custom CA certificate, TLS verification must reject the self-signed cert.
	ConfigureTLS("")
	if _, err := DownloadFile(ts.URL+"/api/file", filepath.Join(destDir, "fail.dx"), nil); err == nil {
		t.Fatal("expected TLS verification error against self-signed server without custom CA")
	}

	// Write the server's leaf certificate as PEM and configure ConfigureTLS.
	cert := ts.Certificate()
	pemBytes := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: cert.Raw})
	caFile := filepath.Join(t.TempDir(), "custom-ca.pem")
	if err := os.WriteFile(caFile, pemBytes, 0600); err != nil {
		t.Fatalf("write CA pem: %v", err)
	}

	warnings := ConfigureTLS(caFile)
	if len(warnings) != 0 {
		t.Fatalf("expected no TLS warnings for valid CA bundle, got %v", warnings)
	}

	finalPath, err := DownloadFile(ts.URL+"/api/file", filepath.Join(destDir, "fallback.bin"), nil)
	if err != nil {
		t.Fatalf("DownloadFile with custom CA failed: %v", err)
	}
	if filepath.Base(finalPath) != "tls-test.dx" {
		t.Fatalf("expected tls-test.dx, got %q", filepath.Base(finalPath))
	}

	// Warning paths keep InsecureSkipVerify=false.
	cfgMissing, warnMissing := BuildTLSConfig(filepath.Join(destDir, "missing.pem"), x509.SystemCertPool)
	if cfgMissing.InsecureSkipVerify || len(warnMissing) == 0 {
		t.Fatalf("expected non-insecure config and warning for missing CA, got insecure=%v warn=%v", cfgMissing.InsecureSkipVerify, warnMissing)
	}
}

func TestRedactSecretsAndTransferErrors(t *testing.T) {
	jwt := "eyJhbGciOiJIUzI1NiJ9.eyJzdWIiOiIxMjMifQ.sig_part_abc"
	raw := "Get \"https://eln.example.org/api/tok/" + jwt + "?k=chemtoken_abc-123_def\": connection refused"
	redacted := RedactSecrets(raw, jwt)

	if strings.Contains(redacted, jwt) {
		t.Fatalf("expected JWT redacted, got %q", redacted)
	}
	if strings.Contains(redacted, "abc-123_def") {
		t.Fatalf("expected full chemtoken redacted, got %q", redacted)
	}
	if RedactError(nil, "secret") != nil {
		t.Fatal("expected nil error for nil input")
	}
	if got := RedactError(errors.New("url secret+1"), "secret+1").Error(); strings.Contains(got, "secret+1") {
		t.Fatalf("expected explicit secret redacted, got %q", got)
	}

	// Simulate closed listener so DownloadFile and UploadFile return redacted transport errors.
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {}))
	closedURL := ts.URL + "/api/v1/third_party_apps/" + jwt
	ts.Close()

	_, dlErr := DownloadFile(closedURL, filepath.Join(t.TempDir(), "x.bin"), nil)
	if dlErr == nil {
		t.Fatal("expected DownloadFile transport error")
	}
	if strings.Contains(dlErr.Error(), jwt) {
		t.Fatalf("DownloadFile leaked JWT in error: %v", dlErr)
	}

	srcFile := filepath.Join(t.TempDir(), "sample.mol")
	if err := os.WriteFile(srcFile, []byte("mol-payload"), 0644); err != nil {
		t.Fatal(err)
	}
	upErr := UploadFile(closedURL, srcFile, nil)
	if upErr == nil {
		t.Fatal("expected UploadFile transport error")
	}
	if strings.Contains(upErr.Error(), jwt) {
		t.Fatalf("UploadFile leaked JWT in error: %v", upErr)
	}
}

func TestUploadFileSendsExactContentLength(t *testing.T) {
	payload := bytes.Repeat([]byte("NMR_SPECTRUM_DATA_"), 2048)
	srcPath := filepath.Join(t.TempDir(), "known_length.dx")
	if err := os.WriteFile(srcPath, payload, 0644); err != nil {
		t.Fatal(err)
	}

	var gotContentLength int64
	var gotBodyLen int64
	var gotAttachmentName string
	var gotFileBytes []byte

	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotContentLength = r.ContentLength
		bodyBytes, err := io.ReadAll(r.Body)
		if err != nil {
			t.Fatalf("read request body: %v", err)
		}
		gotBodyLen = int64(len(bodyBytes))

		r.Body = io.NopCloser(bytes.NewReader(bodyBytes))
		if err := r.ParseMultipartForm(int64(len(bodyBytes)) + 1024); err != nil {
			t.Fatalf("ParseMultipartForm: %v", err)
		}
		gotAttachmentName = r.FormValue("attachmentName")
		f, _, err := r.FormFile("file")
		if err != nil {
			t.Fatalf("FormFile: %v", err)
		}
		defer f.Close()
		gotFileBytes, _ = io.ReadAll(f)
		w.WriteHeader(http.StatusOK)
	}))
	defer ts.Close()

	var lastPct float64
	if err := UploadFile(ts.URL, srcPath, func(_, _ int64, pct float64) { lastPct = pct }); err != nil {
		t.Fatalf("UploadFile failed: %v", err)
	}
	if gotContentLength <= 0 {
		t.Fatalf("expected positive known Content-Length (non-chunked), got %d", gotContentLength)
	}
	if gotContentLength != gotBodyLen {
		t.Fatalf("Content-Length mismatch: header=%d body=%d", gotContentLength, gotBodyLen)
	}
	if gotAttachmentName != "known_length.dx" {
		t.Fatalf("attachmentName = %q, want known_length.dx", gotAttachmentName)
	}
	if !bytes.Equal(gotFileBytes, payload) {
		t.Fatal("uploaded file content mismatch")
	}
	if lastPct != 100 {
		t.Fatalf("expected final progress pct=100, got %v", lastPct)
	}
}
