package agent

import "time"

// Meta 随每次上报带去，服务端用于展示与分组
type Meta struct {
	OS       string `json:"os"`
	Arch     string `json:"arch"`
	Kernel   string `json:"kernel,omitempty"`
	Hostname string `json:"hostname,omitempty"`
	Agent    string `json:"agent"`
	Mode     string `json:"mode,omitempty"` // binary | docker，控制面据此提示升级方式
	// Upgrade 表示该二进制具备自升级能力；旧版 Agent 不会上报，控制面据此提示首次手动升级
	Upgrade bool `json:"self_upgrade,omitempty"`
}

// Collector 平台采集接口：Linux 读 /proc、/sys，macOS / Windows 走系统 API
type Collector interface {
	Collect(now time.Time) (map[string]float64, error)
	Meta() Meta
}
