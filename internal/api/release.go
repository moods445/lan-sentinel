package api

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/home-aio/lan-sentinel/internal/release"
)

// maxAgentReleaseBytes 单个发布产物的上限，防止上游异常把磁盘写满
const maxAgentReleaseBytes = 64 << 20

var releaseClient = &http.Client{Timeout: 5 * time.Minute}

// handleAgentRelease 给 Agent 中继发布产物：优先读本地缓存，缺失时按需从上游回源。
// 内容有内置公钥验签，控制面只做字节中继，即使被攻破也无法伪造升级包。
func (s *Server) handleAgentRelease(w http.ResponseWriter, r *http.Request) {
	version := release.NormalizeVersion(r.PathValue("version"))
	name := r.PathValue("file")
	if !release.ValidVersion(version) || !release.ValidName(name) {
		writeErr(w, http.StatusBadRequest, "invalid release path")
		return
	}
	host := r.URL.Query().Get("host")
	if !hostIDRe.MatchString(host) || !s.authorizeAgent(r, host) {
		writeErr(w, http.StatusUnauthorized, "bad agent token")
		return
	}
	if s.d.DataDir == "" {
		writeErr(w, http.StatusServiceUnavailable, "data dir not configured")
		return
	}
	dir := filepath.Join(s.d.DataDir, "agent-release", "v"+version)
	path := filepath.Join(dir, name)
	if st, err := os.Stat(path); err == nil && st.Mode().IsRegular() {
		http.ServeFile(w, r, path)
		return
	}
	if err := s.fetchAgentRelease(r.Context(), version, name, dir, path); err != nil {
		s.d.Log.Warn("fetch agent release failed", "version", version, "file", name, "err", err)
		writeErr(w, http.StatusBadGateway, err.Error())
		return
	}
	http.ServeFile(w, r, path)
}

func (s *Server) fetchAgentRelease(ctx context.Context, version, name, dir, dst string) error {
	base := strings.TrimRight(s.d.AgentReleaseBase, "/")
	if base == "" {
		return fmt.Errorf("AGENT_RELEASE_BASE 未配置，且本地缓存缺少 %s", name)
	}
	if u, err := url.Parse(base); err != nil || (u.Scheme != "https" && u.Scheme != "http") {
		return fmt.Errorf("invalid AGENT_RELEASE_BASE %q", base)
	}
	if err := os.MkdirAll(dir, 0755); err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(ctx, 5*time.Minute)
	defer cancel()
	u := base + "/v" + version + "/" + name
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return err
	}
	resp, err := releaseClient.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		b, _ := io.ReadAll(io.LimitReader(resp.Body, 256))
		return fmt.Errorf("upstream %s: status %d %s", u, resp.StatusCode, strings.TrimSpace(string(b)))
	}
	if resp.ContentLength > maxAgentReleaseBytes {
		return fmt.Errorf("upstream file too large: %d bytes", resp.ContentLength)
	}
	tmp, err := os.CreateTemp(dir, ".download-*")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	ok := false
	defer func() {
		_ = tmp.Close()
		if !ok {
			_ = os.Remove(tmpName)
		}
	}()
	n, err := io.Copy(tmp, io.LimitReader(resp.Body, maxAgentReleaseBytes+1))
	if err != nil {
		return err
	}
	if n > maxAgentReleaseBytes {
		return fmt.Errorf("upstream file exceeds %d bytes", maxAgentReleaseBytes)
	}
	if err := tmp.Sync(); err != nil {
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Rename(tmpName, dst); err != nil {
		return err
	}
	ok = true
	return nil
}

// agentUpgradeNeeded 判断是否给该主机下发升级指令：容器部署由宿主机拉镜像，控制面只做界面提示。
func (s *Server) agentUpgradeNeeded(kind string, meta map[string]any) bool {
	target := release.NormalizeVersion(s.d.AgentTargetVersion)
	if !release.ValidVersion(target) || kind == "probe" {
		return false
	}
	if metaString(meta, "mode") == "docker" {
		return false
	}
	// 0.5.x 及更早的 Agent 没有升级执行器，只提示手动升级，不下发无效指令
	if !metaBool(meta, "self_upgrade") {
		return false
	}
	cur := release.NormalizeVersion(metaString(meta, "agent"))
	return cur == "" || release.CompareVersions(cur, target) < 0
}

func metaBool(m map[string]any, key string) bool {
	v, _ := m[key].(bool)
	return v
}

func metaString(m map[string]any, key string) string {
	if v, ok := m[key].(string); ok {
		return v
	}
	return ""
}
