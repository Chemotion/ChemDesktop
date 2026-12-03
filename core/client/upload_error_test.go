package client

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
)

func TestServerErrorMessage(t *testing.T) {
	cases := map[string]string{
		`{"error":"Record not found"}`:      "Record not found",
		`{"error":{"file":["is missing"]}}`: `{"file":["is missing"]}`,
		`{"message":"nope"}`:                "nope",
		"  Not Found\n  here ":              "Not Found here",
		"<html><body>404</body></html>":     "",
		"":                                  "",
	}
	for in, want := range cases {
		if got := serverErrorMessage([]byte(in)); got != want {
			t.Errorf("serverErrorMessage(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestUploadKeepsServerStatusAndRedactsToken(t *testing.T) {
	const token = "aaa.bbb.ccc"
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusNotFound)
		_, _ = w.Write([]byte(`{"error":"Record not found for ` + token + `"}`))
	}))
	defer srv.Close()
	path := filepath.Join(t.TempDir(), "f.txt")
	if err := os.WriteFile(path, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}

	err := UploadFile(srv.URL+"/api/v1/public/third_party_apps/"+token, path, nil)
	var se *UploadStatusError
	if !errors.As(err, &se) {
		t.Fatalf("err = %v (%T); want *UploadStatusError", err, err)
	}
	if se.Status != http.StatusNotFound || se.Message != "Record not found for ***" {
		t.Fatalf("got status %d message %q", se.Status, se.Message)
	}
}
