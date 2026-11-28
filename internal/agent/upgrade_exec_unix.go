//go:build !windows

package agent

import (
	"os"
	"syscall"
)

// execSelf 用新二进制在同一 PID 上替换当前进程；
// systemd / procd / launchd 都按 PID 跟踪，无需额外的重启权限。
func execSelf(path string) error {
	args := make([]string, len(os.Args))
	copy(args, os.Args)
	args[0] = path
	return syscall.Exec(path, args, os.Environ())
}

func selfUpgradeSupported() bool { return true }
