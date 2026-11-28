# BUG-001 进程 IO 列表全为 0

## 现象

节点详情「IO 明细 → 热点进程」的读/写速率全部为 `0 B/s`；同一台机器上用 `htop` 可以看到大量进程正在读写。

## 复现步骤

1. 以当前 `docker-compose.yml` 在 Unraid 部署 agent 容器（distroless `nonroot`、`pid: host`、未授予 `SYS_PTRACE`）。
2. 打开面板 `#/node/unraid`，查看 IO 明细。
3. 进程列表存在（CPU/内存正常），但所有 `read_bytes_s` / `write_bytes_s` 均为 0。

## 根因

`/proc/<pid>/io` 的 `read_bytes` / `write_bytes` 仅允许进程属主或具备 `CAP_SYS_PTRACE` 的进程读取。Agent 容器以 `nonroot` 运行，读取宿主上 root 进程的 `/proc/<pid>/io` 返回 `EACCES`，采集逻辑按“不可读则跳过”处理，导致速率恒为 0。

已在 Unraid 实测：

- `--user 65532`：`cat /proc/1/io` → `Permission denied`
- `--user 0 --cap-add SYS_PTRACE`：`cat /proc/1/io` 正常输出

## 期望行为

进程列表的读写速率与 `htop` 一致，能够看到真实正在读写的进程。

## 修复方案

`docker-compose.yml` 的 agent 服务增加：

```yaml
user: "0:0"
cap_add:
  - SYS_PTRACE
```

容器本身已是 `pid: host` 且只读挂载宿主根目录，提升为 root 并授予 `SYS_PTRACE` 后可读取全部宿主进程 IO；server 仍保持 `nonroot`。

## 状态

已修复并部署验证：Unraid agent 以 `user=0:0`、`cap_add=SYS_PTRACE` 运行后，22 个热点进程中 14 个读写速率非 0，与 `htop` 一致。
