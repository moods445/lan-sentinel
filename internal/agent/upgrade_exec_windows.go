//go:build windows

package agent

import "errors"

func execSelf(string) error {
	return errors.New("windows 不支持自动重启，请手动替换并重启 Agent")
}

func selfUpgradeSupported() bool { return false }
