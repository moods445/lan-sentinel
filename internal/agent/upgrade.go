package agent

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"hash"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"

	"github.com/home-aio/lan-sentinel/internal/release"
)

const (
	manifestMaxBytes  = 256 << 10
	signatureMaxBytes = 8 << 10
	artifactMaxBytes  = 64 << 20
	upgradeRetryGap   = 30 * time.Minute
)

// upgradeDirective 是控制面在 sync 响应里下发的升级指令
type upgradeDirective struct {
	Version string `json:"version"`
}

var (
	deployModeOnce sync.Once
	deployModeVal  string
	// selfExecutable 便于测试替换自身路径
	selfExecutable = os.Executable
)

// deployMode 判断 Agent 部署形态。容器内的升级由宿主机拉镜像重建，Agent 只提示不执行。
func deployMode() string {
	deployModeOnce.Do(func() {
		if v := strings.TrimSpace(os.Getenv("SENTINEL_DEPLOY")); v != "" {
			deployModeVal = v
			return
		}
		if _, err := os.Stat("/.dockerenv"); err == nil {
			deployModeVal = "docker"
			return
		}
		if b, err := os.ReadFile("/proc/1/cgroup"); err == nil {
			s := string(b)
			if strings.Contains(s, "docker") || strings.Contains(s, "kubepods") || strings.Contains(s, "containerd") {
				deployModeVal = "docker"
				return
			}
		}
		deployModeVal = "binary"
	})
	return deployModeVal
}

// maybeUpgrade 在每轮上报成功后检查升级指令。失败只记录日志并退避，不影响采集。
func (c *Client) maybeUpgrade(ctx context.Context) {
	d := c.upgrade
	if d == nil {
		return
	}
	target := release.NormalizeVersion(d.Version)
	if !release.ValidVersion(target) || release.CompareVersions(target, agentVersion) <= 0 {
		c.upgrade = nil
		return
	}
	if c.cfg.DisableUpgrade {
		return
	}
	if runtime.GOOS == "windows" {
		c.upgradeWarnOnce("agent upgrade skipped: windows requires manual replacement")
		return
	}
	if deployMode() != "binary" {
		c.upgradeWarnOnce("agent upgrade available but deployment is containerized; upgrade the image instead")
		return
	}
	if release.PublicKey == "" {
		c.upgradeWarnOnce("agent upgrade skipped: release public key not configured")
		return
	}
	if time.Since(c.lastUpgrade) < upgradeRetryGap {
		return
	}
	c.lastUpgrade = time.Now()
	uctx, cancel := context.WithTimeout(ctx, 10*time.Minute)
	defer cancel()
	exe, err := c.stageUpgrade(uctx, target)
	if err != nil {
		c.log.Warn("agent upgrade failed", "target", target, "err", err)
		return
	}
	c.log.Info("agent upgraded, restarting", "from", agentVersion, "to", target)
	if err := execSelf(exe); err != nil {
		c.log.Error("agent exec failed, restart manually", "err", err)
	}
}

func (c *Client) upgradeWarnOnce(msg string) {
	if c.upgradeWarned {
		return
	}
	c.upgradeWarned = true
	c.log.Warn(msg, "current", agentVersion)
}

// stageUpgrade 从控制面获取签名清单与产物，校验后原子替换自身，返回新二进制路径。
// 替换前保留 <exe>.prev，便于人工回滚。
func (c *Client) stageUpgrade(ctx context.Context, target string) (string, error) {
	manifestRaw, err := c.fetchUpgrade(ctx, c.releaseURL(target, release.ManifestName), manifestMaxBytes)
	if err != nil {
		return "", err
	}
	sigRaw, err := c.fetchUpgrade(ctx, c.releaseURL(target, release.SignatureName), signatureMaxBytes)
	if err != nil {
		return "", err
	}
	if err := release.Verify(manifestRaw, string(sigRaw), release.PublicKey); err != nil {
		return "", fmt.Errorf("verify manifest: %w", err)
	}
	m, err := release.Parse(manifestRaw)
	if err != nil {
		return "", err
	}
	if release.CompareVersions(m.Version, target) != 0 {
		return "", fmt.Errorf("manifest version %s does not match target %s", m.Version, target)
	}
	artifact, err := m.Lookup(runtime.GOOS, runtime.GOARCH)
	if err != nil {
		return "", err
	}

	exe, err := selfExecutable()
	if err != nil {
		return "", err
	}
	if real, err := filepath.EvalSymlinks(exe); err == nil {
		exe = real
	}
	tmp, err := os.CreateTemp(filepath.Dir(exe), ".sentinel-agent.new-*")
	if err != nil {
		return "", fmt.Errorf("create temp next to %s: %w", exe, err)
	}
	tmpName := tmp.Name()
	keep := false
	defer func() {
		_ = tmp.Close()
		if !keep {
			_ = os.Remove(tmpName)
		}
	}()

	h := sha256.New()
	n, err := c.downloadArtifact(ctx, c.releaseURL(target, artifact.Name), tmp, h)
	if err != nil {
		return "", err
	}
	if n != artifact.Size {
		return "", fmt.Errorf("artifact size %d != manifest %d", n, artifact.Size)
	}
	if got := hex.EncodeToString(h.Sum(nil)); !strings.EqualFold(got, artifact.SHA256) {
		return "", errors.New("artifact sha256 mismatch")
	}
	if err := tmp.Sync(); err != nil {
		return "", err
	}
	if err := tmp.Chmod(0755); err != nil {
		return "", err
	}
	if err := tmp.Close(); err != nil {
		return "", err
	}

	prev := exe + ".prev"
	_ = os.Remove(prev)
	if err := os.Rename(exe, prev); err != nil {
		return "", fmt.Errorf("backup current binary: %w", err)
	}
	if err := os.Rename(tmpName, exe); err != nil {
		_ = os.Rename(prev, exe)
		return "", fmt.Errorf("replace binary: %w", err)
	}
	keep = true
	return exe, nil
}

func (c *Client) upgradeClient() *http.Client {
	if c.uc != nil {
		return c.uc
	}
	return &http.Client{Timeout: 10 * time.Minute}
}

func (c *Client) releaseURL(version, name string) string {
	return strings.TrimRight(c.cfg.Server, "/") + "/api/v1/agent/release/" +
		url.PathEscape(version) + "/" + url.PathEscape(name) + "?host=" + url.QueryEscape(c.cfg.HostID)
}

func (c *Client) newUpgradeRequest(ctx context.Context, u string) (*http.Request, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return nil, err
	}
	if c.cfg.Token != "" {
		req.Header.Set("Authorization", "Bearer "+c.cfg.Token)
	}
	return req, nil
}

// fetchUpgrade 拉取小文件（清单 / 签名），带大小上限
func (c *Client) fetchUpgrade(ctx context.Context, u string, limit int64) ([]byte, error) {
	req, err := c.newUpgradeRequest(ctx, u)
	if err != nil {
		return nil, err
	}
	resp, err := c.upgradeClient().Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		b, _ := io.ReadAll(io.LimitReader(resp.Body, 256))
		return nil, fmt.Errorf("GET %s: status %d %s", u, resp.StatusCode, strings.TrimSpace(string(b)))
	}
	raw, err := io.ReadAll(io.LimitReader(resp.Body, limit+1))
	if err != nil {
		return nil, err
	}
	if int64(len(raw)) > limit {
		return nil, fmt.Errorf("response exceeds %d bytes", limit)
	}
	return raw, nil
}

// downloadArtifact 流式下载产物并同步计算 sha256，避免在 20MiB 内存上限下整包读入
func (c *Client) downloadArtifact(ctx context.Context, u string, dst io.Writer, h hash.Hash) (int64, error) {
	req, err := c.newUpgradeRequest(ctx, u)
	if err != nil {
		return 0, err
	}
	resp, err := c.upgradeClient().Do(req)
	if err != nil {
		return 0, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		b, _ := io.ReadAll(io.LimitReader(resp.Body, 256))
		return 0, fmt.Errorf("GET %s: status %d %s", u, resp.StatusCode, strings.TrimSpace(string(b)))
	}
	if resp.ContentLength > artifactMaxBytes {
		return 0, fmt.Errorf("artifact too large: %d bytes", resp.ContentLength)
	}
	n, err := io.Copy(io.MultiWriter(dst, h), io.LimitReader(resp.Body, artifactMaxBytes+1))
	if err != nil {
		return n, err
	}
	if n > artifactMaxBytes {
		return n, fmt.Errorf("artifact exceeds %d bytes", artifactMaxBytes)
	}
	return n, nil
}
