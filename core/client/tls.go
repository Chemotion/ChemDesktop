package client

import (
	"crypto/tls"
	"crypto/x509"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

var (
	httpClientMu     sync.RWMutex
	sharedHTTPClient = &http.Client{
		Transport: NewTransport(nil),
	}
)

// NewTransport creates a pooled HTTP transport with transport-level timeouts
// (dial, TLS handshake, and response headers) and no overall request timeout,
// avoiding abrupt cutoffs on slow or multi-gigabyte uploads and downloads.
func NewTransport(tlsCfg *tls.Config) *http.Transport {
	return &http.Transport{
		Proxy: http.ProxyFromEnvironment,
		DialContext: (&net.Dialer{
			Timeout:   30 * time.Second,
			KeepAlive: 30 * time.Second,
		}).DialContext,
		TLSClientConfig:       tlsCfg,
		TLSHandshakeTimeout:   30 * time.Second,
		ResponseHeaderTimeout: 5 * time.Minute,
		ExpectContinueTimeout: 1 * time.Second,
		MaxIdleConns:          100,
		MaxIdleConnsPerHost:   10,
		IdleConnTimeout:       90 * time.Second,
	}
}

// HTTPClient returns the shared hardened HTTP client (custom CA + transport timeouts).
func HTTPClient() *http.Client {
	return getHTTPClient()
}

func getHTTPClient() *http.Client {
	httpClientMu.RLock()
	c := sharedHTTPClient
	httpClientMu.RUnlock()
	return c
}

// ResolveCertPath resolves a CA certificate path. Empty or absolute paths are
// returned as-is. Relative paths are checked next to the running executable
// first, then inside appDataDir, falling back to the relative path itself.
func ResolveCertPath(p, exeDir, appDataDir string) string {
	p = strings.TrimSpace(p)
	if p == "" || filepath.IsAbs(p) {
		return p
	}
	if exeDir != "" {
		candidate := filepath.Join(exeDir, p)
		if info, err := os.Stat(candidate); err == nil && !info.IsDir() {
			return candidate
		}
	}
	if appDataDir != "" {
		candidate := filepath.Join(appDataDir, p)
		if info, err := os.Stat(candidate); err == nil && !info.IsDir() {
			return candidate
		}
	}
	return p
}

// BuildTLSConfig constructs a TLS configuration using system root certificates
// plus an optional institutional/self-signed PEM CA bundle at crtPath.
func BuildTLSConfig(crtPath string, systemPool func() (*x509.CertPool, error)) (*tls.Config, []string) {
	var warnings []string
	var pool *x509.CertPool

	if systemPool != nil {
		p, err := systemPool()
		if err != nil || p == nil {
			if err != nil {
				warnings = append(warnings, "cannot load system certificate pool, using custom CA only: "+err.Error())
			} else {
				warnings = append(warnings, "system certificate pool unavailable, using custom CA only")
			}
		} else {
			pool = p
		}
	}
	if pool == nil {
		pool = x509.NewCertPool()
	}

	crtPath = strings.TrimSpace(crtPath)
	if crtPath != "" {
		data, err := os.ReadFile(crtPath)
		if err != nil {
			warnings = append(warnings, "cannot read CA certificate file "+crtPath+": "+err.Error())
		} else if !pool.AppendCertsFromPEM(data) {
			warnings = append(warnings, "no valid PEM certificates found in "+crtPath)
		}
	}

	return &tls.Config{
		MinVersion:         tls.VersionTLS12,
		InsecureSkipVerify: false,
		RootCAs:            pool,
	}, warnings
}

// ConfigureTLS rebuilds the shared HTTP client with an optional custom CA PEM
// bundle and closes idle connections on the previous transport.
func ConfigureTLS(crtPath string) []string {
	cfg, warnings := BuildTLSConfig(crtPath, x509.SystemCertPool)
	nextClient := &http.Client{
		Transport: NewTransport(cfg),
	}

	httpClientMu.Lock()
	prev := sharedHTTPClient
	sharedHTTPClient = nextClient
	httpClientMu.Unlock()

	if prev != nil {
		if tr, ok := prev.Transport.(*http.Transport); ok {
			tr.CloseIdleConnections()
		}
	}
	return warnings
}
