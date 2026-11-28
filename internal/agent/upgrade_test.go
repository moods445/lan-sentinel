package agent

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/home-aio/lan-sentinel/internal/release"
)

// upgradeServer 模拟控制面发布中继：返回签名清单与产物
func upgradeServer(t *testing.T, priv string, payload []byte, tamper bool) *httptest.Server {
	t.Helper()
	key := release.CandidateKeys(runtime.GOOS, runtime.GOARCH)[0]
	name := "sentinel-agent-" + key
	if runtime.GOOS == "windows" {
		name += ".exe"
	}
	sum := sha256.Sum256(payload)
	manifest := release.Manifest{Version: "0.6.0", Files: map[string]release.File{
		key: {Name: name, SHA256: hex.EncodeToString(sum[:]), Size: int64(len(payload))},
	}}
	raw, err := json.Marshal(manifest)
	if err != nil {
		t.Fatal(err)
	}
	sig, err := release.Sign(raw, priv)
	if err != nil {
		t.Fatal(err)
	}
	served := payload
	if tamper {
		served = []byte("tampered")
	}
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("host") != "h1" {
			http.Error(w, "missing host", http.StatusUnauthorized)
			return
		}
		switch filepath.Base(r.URL.Path) {
		case release.ManifestName:
			w.Write(raw)
		case release.SignatureName:
			w.Write([]byte(sig))
		case name:
			w.Write(served)
		default:
			http.NotFound(w, r)
		}
	}))
}

func TestStageUpgradeReplacesBinary(t *testing.T) {
	priv, pub, err := release.GenerateKey()
	if err != nil {
		t.Fatal(err)
	}
	oldPub := release.PublicKey
	release.PublicKey = pub
	defer func() { release.PublicKey = oldPub }()

	payload := []byte("#!/bin/sh\necho upgraded\n")
	srv := upgradeServer(t, priv, payload, false)
	defer srv.Close()

	dir := t.TempDir()
	exe := filepath.Join(dir, "sentinel-agent")
	if err := os.WriteFile(exe, []byte("old"), 0755); err != nil {
		t.Fatal(err)
	}
	oldSelf := selfExecutable
	selfExecutable = func() (string, error) { return exe, nil }
	defer func() { selfExecutable = oldSelf }()

	c := testClient(t, srv.URL)
	got, err := c.stageUpgrade(context.Background(), "0.6.0")
	if err != nil {
		t.Fatalf("stage upgrade: %v", err)
	}
	if got != exe {
		t.Fatalf("exe = %q, want %q", got, exe)
	}
	newRaw, err := os.ReadFile(exe)
	if err != nil {
		t.Fatal(err)
	}
	if string(newRaw) != string(payload) {
		t.Fatalf("binary content = %q", newRaw)
	}
	if prev, err := os.ReadFile(exe + ".prev"); err != nil || string(prev) != "old" {
		t.Fatalf("backup = %q, %v", prev, err)
	}
}

func TestStageUpgradeRejectsTamperedArtifact(t *testing.T) {
	priv, pub, err := release.GenerateKey()
	if err != nil {
		t.Fatal(err)
	}
	oldPub := release.PublicKey
	release.PublicKey = pub
	defer func() { release.PublicKey = oldPub }()

	srv := upgradeServer(t, priv, []byte("expected"), true)
	defer srv.Close()

	dir := t.TempDir()
	exe := filepath.Join(dir, "sentinel-agent")
	if err := os.WriteFile(exe, []byte("old"), 0755); err != nil {
		t.Fatal(err)
	}
	oldSelf := selfExecutable
	selfExecutable = func() (string, error) { return exe, nil }
	defer func() { selfExecutable = oldSelf }()

	c := testClient(t, srv.URL)
	if _, err := c.stageUpgrade(context.Background(), "0.6.0"); err == nil {
		t.Fatal("tampered artifact accepted")
	}
	if raw, _ := os.ReadFile(exe); string(raw) != "old" {
		t.Fatalf("binary was replaced: %q", raw)
	}
}
