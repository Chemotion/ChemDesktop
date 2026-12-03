package client

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime"
	"mime/multipart"
	"net/http"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"strings"
)

// ProgressCallback is called during file transfers to report progress.
type ProgressCallback func(bytesRead int64, totalBytes int64, percentage float64)

type progressReader struct {
	r     io.Reader
	total int64
	read  int64
	cb    ProgressCallback
}

func (pr *progressReader) Read(p []byte) (n int, err error) {
	n, err = pr.r.Read(p)
	pr.read += int64(n)
	if pr.cb != nil {
		pct := float64(-1)
		if pr.total > 0 {
			pct = float64(pr.read) / float64(pr.total) * 100
		}
		pr.cb(pr.read, pr.total, pct)
	}
	return n, err
}

// ParseUrl decodes a custom chemotion:// URL or validates an HTTP(S) URL.
func ParseUrl(inputUrl string) (string, error) {
	u, err := url.Parse(inputUrl)
	if err != nil {
		return "", err
	}
	if strings.EqualFold(u.Scheme, "chemotion") {
		parsed := u.Query().Get("url")
		if parsed == "" {
			return "", errors.New("invalid url parameter")
		}
		u, err = url.Parse(parsed)
		if err != nil {
			return "", err
		}
	}
	if (!strings.EqualFold(u.Scheme, "http") && !strings.EqualFold(u.Scheme, "https")) || u.Host == "" {
		return "", errors.New("invalid url: must be http or https with non-empty host")
	}
	return u.String(), nil
}

func stripUnsafePathChars(s string) string {
	return strings.Map(func(r rune) rune {
		if r < 32 || r == 127 || strings.ContainsRune(`<>:"/\|?*`, r) {
			return -1
		}
		return r
	}, s)
}

// SanitizeHostForPath converts a host string into a safe single directory name.
func SanitizeHostForPath(host string) string {
	s := strings.TrimSpace(host)
	s = strings.NewReplacer(":", "_", "/", "_", `\`, "_").Replace(s)
	s = stripUnsafePathChars(s)
	if s == "" || s == "." || s == ".." {
		return "Unknown"
	}
	return s
}

// ExtractAuthToken extracts the last segment of the decoded URL.
func ExtractAuthToken(decodedUrl string) string {
	lastSlash := strings.LastIndex(decodedUrl, "/")
	if lastSlash < 0 || lastSlash == len(decodedUrl)-1 {
		return ""
	}
	return decodedUrl[lastSlash+1:]
}

// ExtractOriginHost extracts the host name from the URL.
func ExtractOriginHost(rawUrl string) string {
	if rawUrl == "" {
		return "Unknown"
	}
	// If it starts with chemotion://, first parse the nested URL
	if strings.HasPrefix(strings.ToLower(rawUrl), "chemotion://") {
		parsed, err := ParseUrl(rawUrl)
		if err == nil && parsed != "" {
			rawUrl = parsed
		}
	}
	u, err := url.Parse(rawUrl)
	if err != nil || u.Host == "" {
		return "Unknown"
	}
	return u.Host
}

// DecodeTokenExpiration extracts the expiration claim (exp) from a JWT token.
func DecodeTokenExpiration(token string) int64 {
	parts := strings.Split(token, ".")
	if len(parts) != 3 {
		return 0
	}
	payloadSegment := parts[1]

	// Add base64 padding
	switch len(payloadSegment) % 4 {
	case 2:
		payloadSegment += "=="
	case 3:
		payloadSegment += "="
	}

	data, err := base64.URLEncoding.DecodeString(payloadSegment)
	if err != nil {
		return 0
	}

	var payload map[string]interface{}
	if err := json.Unmarshal(data, &payload); err != nil {
		return 0
	}

	if expVal, ok := payload["exp"]; ok {
		if expNum, ok := expVal.(float64); ok {
			return int64(expNum)
		}
	}
	return 0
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

// extractContentDispositionFilename extracts and sanitizes a filename from a
// Content-Disposition header. It prefers standard RFC 6266 parsing via
// mime.ParseMediaType and falls back to permissive unquoted parameter parsing
// for servers such as Chemotion ELN that emit unquoted filenames containing
// spaces or parentheses (e.g. "attachment; filename=NMR spectrum (1).dx").
func extractContentDispositionFilename(cd string) string {
	cd = strings.TrimSpace(cd)
	if cd == "" {
		return ""
	}
	var rawFn string
	if _, params, err := mime.ParseMediaType(cd); err == nil {
		rawFn = params["filename"]
	}
	if rawFn == "" {
		for _, part := range strings.Split(cd, ";") {
			part = strings.TrimSpace(part)
			eqIdx := strings.IndexByte(part, '=')
			if eqIdx <= 0 {
				continue
			}
			key := strings.TrimSpace(part[:eqIdx])
			if !strings.EqualFold(key, "filename") {
				continue
			}
			val := strings.TrimSpace(part[eqIdx+1:])
			if len(val) >= 2 && val[0] == '"' && val[len(val)-1] == '"' {
				val = val[1 : len(val)-1]
			}
			rawFn = val
			break
		}
	}
	if rawFn == "" {
		return ""
	}
	// Normalize Windows backslashes so traversal is stripped on all OSes.
	normalized := strings.ReplaceAll(rawFn, `\`, "/")
	safeName := stripUnsafePathChars(path.Base(normalized))
	if safeName == "" || safeName == "." || safeName == ".." {
		return ""
	}
	return safeName
}

// DownloadFile downloads a file and reports download progress.
func DownloadFile(downloadUrl string, destPath string, cb ProgressCallback) (string, error) {
	return DownloadFileContext(context.Background(), downloadUrl, destPath, cb)
}

// DownloadFileContext downloads a file using ctx for cancellation and reports progress.
func DownloadFileContext(ctx context.Context, downloadUrl string, destPath string, cb ProgressCallback) (string, error) {
	token := ExtractAuthToken(downloadUrl)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, downloadUrl, nil)
	if err != nil {
		return "", RedactError(err, token)
	}
	resp, err := getHTTPClient().Do(req)
	if err != nil {
		return "", RedactError(err, token)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
		return "", fmt.Errorf("bad status code: %d", resp.StatusCode)
	}

	// Extract filename from Content-Disposition if present
	filename := filepath.Base(destPath)
	if cdFn := extractContentDispositionFilename(resp.Header.Get("Content-Disposition")); cdFn != "" {
		filename = cdFn
	}

	// Ensure destination directory exists
	destDir := filepath.Dir(destPath)
	if err := os.MkdirAll(destDir, 0755); err != nil {
		return "", err
	}

	out, finalPath, err := createUniqueFile(destDir, filename)
	if err != nil {
		return "", err
	}

	pr := &progressReader{
		r:     resp.Body,
		total: resp.ContentLength,
		cb:    cb,
	}

	if _, err := io.Copy(out, pr); err != nil {
		_ = out.Close()
		_ = os.Remove(finalPath)
		return "", RedactError(err, token)
	}

	if err := out.Close(); err != nil {
		_ = os.Remove(finalPath)
		return "", err
	}

	return finalPath, nil
}

// buildMultipartUpload constructs a streamed multipart body with an exact
// known Content-Length (framing buffers around an io.LimitReader over file) so
// strict reverse proxies never require chunked transfer encoding and large
// uploads do not buffer file bytes in RAM.
func buildMultipartUpload(file *os.File, fileSize int64, baseName string, cb ProgressCallback) (io.Reader, string, int64, error) {
	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	if _, err := mw.CreateFormFile("file", baseName); err != nil {
		return nil, "", 0, err
	}
	headBytes := append([]byte(nil), buf.Bytes()...)
	buf.Reset()

	// Write remaining field and closing boundary on the SAME writer so it
	// emits the required leading CRLF ("\r\n--<boundary>") after file bytes.
	if err := mw.WriteField("attachmentName", baseName); err != nil {
		return nil, "", 0, err
	}
	if err := mw.Close(); err != nil {
		return nil, "", 0, err
	}
	tailBytes := append([]byte(nil), buf.Bytes()...)

	totalLen := int64(len(headBytes)) + fileSize + int64(len(tailBytes))
	body := io.MultiReader(
		bytes.NewReader(headBytes),
		&progressReader{r: io.LimitReader(file, fileSize), total: fileSize, cb: cb},
		bytes.NewReader(tailBytes),
	)
	return body, mw.FormDataContentType(), totalLen, nil
}

// UploadFile uploads a local file to the api endpoint via known-length streaming multipart POST.
func UploadFile(uploadUrl string, filePath string, cb ProgressCallback) error {
	return UploadFileContext(context.Background(), uploadUrl, filePath, cb)
}

// UploadFileContext uploads a local file using ctx for cancellation via known-length streaming multipart POST.
func UploadFileContext(ctx context.Context, uploadUrl string, filePath string, cb ProgressCallback) error {
	token := ExtractAuthToken(uploadUrl)

	file, err := os.Open(filePath)
	if err != nil {
		return err
	}
	defer file.Close()

	info, err := file.Stat()
	if err != nil {
		return err
	}
	fileSize := info.Size()
	baseName := filepath.Base(filePath)

	body, contentType, totalLen, err := buildMultipartUpload(file, fileSize, baseName, cb)
	if err != nil {
		return err
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, uploadUrl, body)
	if err != nil {
		return RedactError(err, token)
	}
	req.ContentLength = totalLen
	req.Header.Set("Content-Type", contentType)

	resp, err := getHTTPClient().Do(req)
	if err != nil {
		return RedactError(err, token)
	}
	defer resp.Body.Close()

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		raw, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
		return &UploadStatusError{Status: resp.StatusCode, Message: RedactSecrets(serverErrorMessage(raw), token)}
	}

	return nil
}

// UploadStatusError is an upload the server answered with a non-2xx status.
// Message is the server's own explanation, if it gave a short one.
type UploadStatusError struct {
	Status  int
	Message string
}

func (e *UploadStatusError) Error() string {
	if e.Message == "" {
		return fmt.Sprintf("failed upload with status: %d", e.Status)
	}
	return fmt.Sprintf("failed upload with status: %d (%s)", e.Status, e.Message)
}

// serverErrorMessage extracts a one-line explanation from an error response:
// Chemotion ELN (Grape) answers {"error": "..."}; a short plain-text body is
// used as is; anything else (an HTML error page, say) gives "".
func serverErrorMessage(body []byte) string {
	var msg string
	var obj struct {
		Error   any    `json:"error"`
		Message string `json:"message"`
	}
	if json.Unmarshal(body, &obj) == nil {
		switch v := obj.Error.(type) {
		case string:
			msg = v
		case nil:
			msg = obj.Message
		default:
			if b, err := json.Marshal(v); err == nil {
				msg = string(b)
			}
		}
	} else if text := strings.TrimSpace(string(body)); text != "" && !strings.HasPrefix(text, "<") {
		msg = text
	}
	msg = strings.Join(strings.Fields(msg), " ")
	if r := []rune(msg); len(r) > 200 {
		msg = string(r[:200]) + "…"
	}
	return msg
}
