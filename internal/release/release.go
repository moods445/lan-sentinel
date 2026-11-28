// Package release 定义 Agent 发布清单、Ed25519 签名校验与版本比较。
// 清单由 CI 用离线私钥签名并随 Release 发布，Agent 内置公钥验签；
// 控制面只负责转发字节，即使被攻破也无法伪造升级包。
package release

import (
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"strconv"
	"strings"
)

const (
	// ManifestName 随 Release 发布的清单文件名
	ManifestName = "agent-manifest.json"
	// SignatureName 清单的分离签名文件名（base64 编码的 Ed25519 签名）
	SignatureName = "agent-manifest.json.sig"
)

var (
	versionRe = regexp.MustCompile(`^[0-9]+(\.[0-9]+){1,3}([-.+][A-Za-z0-9.-]+)?$`)
	nameRe    = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,63}$`)
	sha256Re  = regexp.MustCompile(`^[a-fA-F0-9]{64}$`)
)

// ErrSignature 表示清单签名与内置公钥不匹配
var ErrSignature = errors.New("manifest signature mismatch")

// File 是清单里的单个产物
type File struct {
	Name   string `json:"name"`
	SHA256 string `json:"sha256"`
	Size   int64  `json:"size"`
}

// Manifest 是签名覆盖的发布清单
type Manifest struct {
	Version string          `json:"version"`
	Files   map[string]File `json:"files"`
}

// NormalizeVersion 去掉空白与前缀 v
func NormalizeVersion(v string) string {
	return strings.TrimPrefix(strings.TrimSpace(v), "v")
}

// ValidVersion 校验版本号是否可用于拼接下载地址
func ValidVersion(v string) bool {
	return versionRe.MatchString(NormalizeVersion(v))
}

// ValidName 校验文件名：只允许单层、无路径分隔符
func ValidName(name string) bool {
	return nameRe.MatchString(name) && !strings.Contains(name, "..")
}

// Parse 解析并校验清单结构
func Parse(raw []byte) (Manifest, error) {
	var m Manifest
	if err := json.Unmarshal(raw, &m); err != nil {
		return m, fmt.Errorf("parse manifest: %w", err)
	}
	m.Version = NormalizeVersion(m.Version)
	if !ValidVersion(m.Version) {
		return m, fmt.Errorf("invalid manifest version %q", m.Version)
	}
	if len(m.Files) == 0 {
		return m, errors.New("manifest has no files")
	}
	for k, f := range m.Files {
		if !ValidName(f.Name) {
			return m, fmt.Errorf("invalid file name %q", f.Name)
		}
		if !sha256Re.MatchString(f.SHA256) {
			return m, fmt.Errorf("invalid sha256 for %s", k)
		}
		if f.Size <= 0 {
			return m, fmt.Errorf("invalid size for %s", k)
		}
	}
	return m, nil
}

// Lookup 按目标平台的候选键查找产物
func (m Manifest) Lookup(goos, goarch string) (File, error) {
	for _, key := range CandidateKeys(goos, goarch) {
		if f, ok := m.Files[key]; ok {
			return f, nil
		}
	}
	return File{}, fmt.Errorf("manifest has no artifact for %s/%s", goos, goarch)
}

// CandidateKeys 返回平台键候选：arm 可能出现在 armv7 / arm 两个命名下
func CandidateKeys(goos, goarch string) []string {
	if goarch == "arm" {
		return []string{goos + "-armv7", goos + "-arm"}
	}
	return []string{goos + "-" + goarch}
}

// Sign 用 base64 编码的 Ed25519 私钥种子签名清单，返回 base64 签名
func Sign(manifest []byte, key string) (string, error) {
	seed, err := decodeKey(key, ed25519.SeedSize)
	if err != nil {
		return "", err
	}
	sig := ed25519.Sign(ed25519.NewKeyFromSeed(seed), manifest)
	return base64.StdEncoding.EncodeToString(sig), nil
}

// Verify 校验清单签名
func Verify(manifest []byte, sigB64, pubKey string) error {
	pub, err := decodeKey(pubKey, ed25519.PublicKeySize)
	if err != nil {
		return err
	}
	sig, err := base64.StdEncoding.DecodeString(strings.TrimSpace(sigB64))
	if err != nil || len(sig) != ed25519.SignatureSize {
		return errors.New("invalid signature encoding")
	}
	if !ed25519.Verify(ed25519.PublicKey(pub), manifest, sig) {
		return ErrSignature
	}
	return nil
}

// GenerateKey 生成一对 base64 编码的 Ed25519 密钥
func GenerateKey() (privB64, pubB64 string, err error) {
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		return "", "", err
	}
	return base64.StdEncoding.EncodeToString(priv.Seed()), base64.StdEncoding.EncodeToString(pub), nil
}

// CompareVersions 比较数字版本号：a>b 返回 1，相等 0，小于 -1；忽略预发布后缀
func CompareVersions(a, b string) int {
	pa, pb := parseParts(a), parseParts(b)
	for i := 0; i < 3; i++ {
		switch {
		case pa[i] > pb[i]:
			return 1
		case pa[i] < pb[i]:
			return -1
		}
	}
	return 0
}

func parseParts(v string) [3]int {
	var out [3]int
	parts := strings.Split(NormalizeVersion(v), ".")
	for i := 0; i < 3 && i < len(parts); i++ {
		s := parts[i]
		if j := strings.IndexAny(s, "-+"); j >= 0 {
			s = s[:j]
		}
		n, err := strconv.Atoi(s)
		if err != nil {
			return out
		}
		out[i] = n
	}
	return out
}

func decodeKey(s string, size int) ([]byte, error) {
	s = strings.TrimSpace(s)
	for _, dec := range []func(string) ([]byte, error){
		base64.StdEncoding.DecodeString,
		base64.RawStdEncoding.DecodeString,
		hex.DecodeString,
	} {
		if b, err := dec(s); err == nil && len(b) == size {
			return b, nil
		}
	}
	return nil, fmt.Errorf("key must be %d bytes encoded as base64 or hex", size)
}
