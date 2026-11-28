# TODO v1

最小可编码单元清单。完成一项将 `[ ]` 改为 `[x]`，并与实际进度保持同步。

- [x] Agent 采集 IO 明细：Linux `/proc/diskstats` + `/proc/PID/io|stat|statm`，macOS/Windows 走 gopsutil（60s 低频，设备速率/IOPS/忙碌度/延迟/队列 + 热点进程）
- [x] sync 协议与存储：`detail` 快照字段，落 `host_io_latest`（仅最新值，7 天清理），IO 摘要写窄表指标供趋势图
- [x] 控制面接口：`GET /api/v1/hosts/{id}/detail`（兼容旧 `/io`）
- [x] 明细扩展到 CPU / 内存 / 网络 / 负载：每核使用率、内存/缓存/Swap、每网卡速率与错误、loadavg 与阻塞进程
- [x] 面板：CPU/内存/网络/负载/IO 五个明细面板，列表默认前 3 行、其余折叠可展开
- [x] 面板：右侧半透明浮动目录（锚点跳转 + 滚动高亮），窄屏自动隐藏
- [x] 面板：明细表格默认支持表头排序，展开/收起按钮移至表格右上角
- [x] 验证：`go test ./...`、`go vet`、linux/darwin/windows 交叉编译、临时 PG + Agent 联调、浏览器渲染
- [x] 修复 BUG-001：agent 容器以 root + `SYS_PTRACE` 运行，恢复宿主进程 IO 采集
- [x] 明细采样间隔可按主机配置（`detail_interval_s`，1s–1h），UI 自动刷新支持 1s，展开/排序状态跨刷新保留
- [x] 兼容旧版 Agent：0.2.x 指标模式、0.3/0.4 旧 `io` 字段、0.4+ `detail` 均可解析；旧 Agent 页面显示兼容模式提示
- [x] Unraid 以 Docker 部署最新 Agent（v0.5.x，root + SYS_PTRACE + 0.20 核）
- [x] Agent 静默升级：控制面 `AGENT_TARGET_VERSION` 下发 → Ed25519 签名清单验签 → 原子替换 + exec 自重启（systemd/procd/launchd，保留 `.prev` 回滚）
- [x] Docker Agent 升级提醒：上报 `meta.mode` / `meta.self_upgrade`，面板区分「待升级 / 需手动升级 / 首次需手动」，容器内不自我替换
- [x] 发布链路：`cmd/agentsign` 生成并签名 `agent-manifest.json`，公钥内置、私钥走 CI Secret `AGENT_SIGNING_KEY`；控制面按需中继发布产物并本地缓存
- [x] 全量升级可连接 Agent 到 v0.6.0：unraid（Docker 控制面 + Agent）、N1（arm64 init.d）、macOS（LaunchAgent）、Windows（计划任务）；debian-server 无 SSH 凭据暂未升级
