// Package main 是发布辅助工具：生成签名密钥、生成 Agent 发布清单并签名。
//
//	go run ./cmd/agentsign keygen -out agent-signing.key
//	go run ./cmd/agentsign manifest -dir dist -version 0.6.0 -out dist/agent-manifest.json
//	go run ./cmd/agentsign sign -key agent-signing.key -in dist/agent-manifest.json -out dist/agent-manifest.json.sig
package main

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/home-aio/lan-sentinel/internal/release"
)

func main() {
	if len(os.Args) < 2 {
		usage()
	}
	switch os.Args[1] {
	case "keygen":
		keygen(os.Args[2:])
	case "manifest":
		manifest(os.Args[2:])
	case "sign":
		sign(os.Args[2:])
	case "verify":
		verify(os.Args[2:])
	case "-h", "--help", "help":
		usage()
	default:
		fmt.Fprintf(os.Stderr, "unknown command %q\n", os.Args[1])
		usage()
	}
}

func usage() {
	fmt.Fprint(os.Stderr, `agentsign - LanSentinel Agent 发布工具

  keygen   -out agent-signing.key                         生成 Ed25519 密钥（私钥文件 0600）
  manifest -dir dist -version 0.6.0 -out dist/agent-manifest.json
  sign     -key agent-signing.key -in m.json -out m.json.sig
  verify   -pub <base64> -in m.json -sig m.json.sig
`)
	os.Exit(2)
}

// keygen 把 base64 私钥种子写入文件（0600），公钥打印到标准输出，供内置到 Agent。
func keygen(args []string) {
	fs := flag.NewFlagSet("keygen", flag.ExitOnError)
	out := fs.String("out", "agent-signing.key", "private key output file")
	_ = fs.Parse(args)
	priv, pub, err := release.GenerateKey()
	if err != nil {
		fail(err)
	}
	if err := os.WriteFile(*out, []byte(priv+"\n"), 0600); err != nil {
		fail(err)
	}
	fmt.Println("private key:", *out, "(gitignored, 放进 CI Secret AGENT_SIGNING_KEY)")
	fmt.Println("public key:", pub)
}

// manifest 扫描目录里的 sentinel-agent-* 产物，生成带 sha256 的清单。
func manifest(args []string) {
	fs := flag.NewFlagSet("manifest", flag.ExitOnError)
	dir := fs.String("dir", "dist", "release assets directory")
	version := fs.String("version", "", "release version, e.g. 0.6.0")
	out := fs.String("out", "", "manifest output (default <dir>/agent-manifest.json)")
	_ = fs.Parse(args)
	v := release.NormalizeVersion(*version)
	if !release.ValidVersion(v) {
		fail(fmt.Errorf("invalid version %q", *version))
	}
	if *out == "" {
		*out = filepath.Join(*dir, release.ManifestName)
	}
	entries, err := os.ReadDir(*dir)
	if err != nil {
		fail(err)
	}
	m := release.Manifest{Version: v, Files: map[string]release.File{}}
	for _, e := range entries {
		name := e.Name()
		if e.IsDir() || !strings.HasPrefix(name, "sentinel-agent-") {
			continue
		}
		key := strings.TrimSuffix(strings.TrimPrefix(name, "sentinel-agent-"), ".exe")
		if !release.ValidName(key) || !strings.Contains(key, "-") {
			continue
		}
		raw, err := os.ReadFile(filepath.Join(*dir, name))
		if err != nil {
			fail(err)
		}
		sum := sha256.Sum256(raw)
		m.Files[key] = release.File{Name: name, SHA256: hex.EncodeToString(sum[:]), Size: int64(len(raw))}
	}
	if len(m.Files) == 0 {
		fail(fmt.Errorf("no sentinel-agent-* artifacts in %s", *dir))
	}
	raw, err := json.MarshalIndent(m, "", "  ")
	if err != nil {
		fail(err)
	}
	if err := os.WriteFile(*out, append(raw, '\n'), 0644); err != nil {
		fail(err)
	}
	keys := make([]string, 0, len(m.Files))
	for k := range m.Files {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	fmt.Printf("manifest %s: %d artifacts (%s)\n", *out, len(keys), strings.Join(keys, ", "))
}

func sign(args []string) {
	fs := flag.NewFlagSet("sign", flag.ExitOnError)
	key := fs.String("key", "", "base64 private key file")
	in := fs.String("in", "", "manifest file")
	out := fs.String("out", "", "signature output")
	_ = fs.Parse(args)
	if *key == "" || *in == "" || *out == "" {
		usage()
	}
	kraw, err := os.ReadFile(*key)
	if err != nil {
		fail(err)
	}
	raw, err := os.ReadFile(*in)
	if err != nil {
		fail(err)
	}
	sig, err := release.Sign(raw, strings.TrimSpace(string(kraw)))
	if err != nil {
		fail(err)
	}
	if err := os.WriteFile(*out, []byte(sig+"\n"), 0644); err != nil {
		fail(err)
	}
	fmt.Println("signature:", *out)
}

func verify(args []string) {
	fs := flag.NewFlagSet("verify", flag.ExitOnError)
	pub := fs.String("pub", "", "base64 public key")
	in := fs.String("in", "", "manifest file")
	sig := fs.String("sig", "", "signature file")
	_ = fs.Parse(args)
	if *pub == "" || *in == "" || *sig == "" {
		usage()
	}
	raw, err := os.ReadFile(*in)
	if err != nil {
		fail(err)
	}
	sraw, err := os.ReadFile(*sig)
	if err != nil {
		fail(err)
	}
	if err := release.Verify(raw, string(sraw), *pub); err != nil {
		fail(err)
	}
	fmt.Println("signature ok")
}

func fail(err error) {
	fmt.Fprintln(os.Stderr, "agentsign:", err)
	os.Exit(1)
}
