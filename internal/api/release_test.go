package api

import (
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
)

func TestAgentReleaseServesCacheAfterAuth(t *testing.T) {
	dataDir := t.TempDir()
	dir := filepath.Join(dataDir, "agent-release", "v0.6.0")
	if err := os.MkdirAll(dir, 0755); err != nil {
		t.Fatal(err)
	}
	body := []byte(`{"version":"0.6.0","files":{}}`)
	if err := os.WriteFile(filepath.Join(dir, "agent-manifest.json"), body, 0644); err != nil {
		t.Fatal(err)
	}
	s := New(Deps{
		AgentToken: "tok", DataDir: dataDir,
		Log: slog.New(slog.NewTextHandler(io.Discard, nil)),
	})
	h := s.Handler()

	req := httptest.NewRequest(http.MethodGet, "/api/v1/agent/release/0.6.0/agent-manifest.json?host=h1", nil)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("no token status = %d, want 401", rec.Code)
	}

	req = httptest.NewRequest(http.MethodGet, "/api/v1/agent/release/0.6.0/agent-manifest.json?host=h1", nil)
	req.Header.Set("Authorization", "Bearer tok")
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, body = %s", rec.Code, rec.Body.String())
	}
	if rec.Body.String() != string(body) {
		t.Fatalf("body = %q", rec.Body.String())
	}
}

func TestAgentReleaseRejectsBadPaths(t *testing.T) {
	s := New(Deps{
		AgentToken: "tok", DataDir: t.TempDir(),
		Log: slog.New(slog.NewTextHandler(io.Discard, nil)),
	})
	h := s.Handler()
	for _, p := range []string{
		"/api/v1/agent/release/../x/agent-manifest.json?host=h1",
		"/api/v1/agent/release/0.6.0/.hidden?host=h1",
		"/api/v1/agent/release/0.6.0/agent-manifest.json?host=../x",
	} {
		req := httptest.NewRequest(http.MethodGet, p, nil)
		req.Header.Set("Authorization", "Bearer tok")
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if rec.Code == http.StatusOK {
			t.Fatalf("path %q accepted", p)
		}
	}
}
