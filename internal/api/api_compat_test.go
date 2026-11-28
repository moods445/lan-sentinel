package api

import (
	"encoding/json"
	"testing"
)

// 三代 Agent 的上报载荷都必须能解析：0.2.x 只有 metrics，0.3/0.4 早期带 io，0.4+ 带 detail。
func TestEffectiveDetailAgentCompat(t *testing.T) {
	cases := []struct {
		name       string
		payload    string
		wantDetail bool
		wantIOTag  string
	}{
		{
			name:       "0.2 metrics only",
			payload:    `{"host":{"id":"old"},"ts":"2026-11-28T12:00:00Z","metrics":{"cpu_pct":1.5},"detail_interval_s":1}`,
			wantDetail: false,
		},
		{
			name: "0.3 legacy io",
			payload: `{"host":{"id":"legacy"},"metrics":{},` +
				`"io":{"summary":{"read_bytes_s":1024},"devices":[{"name":"sda"}],"procs":[{"pid":7,"name":"dd"}]}}`,
			wantDetail: true,
			wantIOTag:  "legacy",
		},
		{
			name: "0.4 detail",
			payload: `{"host":{"id":"new"},"metrics":{},` +
				`"detail":{"cpu":{"usage_pct":3.2},"io":{"summary":{"write_bytes_s":2048}},"procs":[{"pid":8,"name":"cp"}]}}`,
			wantDetail: true,
			wantIOTag:  "new",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var p syncPayload
			if err := json.Unmarshal([]byte(tc.payload), &p); err != nil {
				t.Fatalf("unmarshal: %v", err)
			}
			d := effectiveDetail(p)
			if (d != nil) != tc.wantDetail {
				t.Fatalf("detail = %v, want %v", d, tc.wantDetail)
			}
			if d == nil {
				return
			}
			switch tc.wantIOTag {
			case "legacy":
				if len(d.Procs) != 1 || d.Procs[0].PID != 7 || len(d.IO.Devices) != 1 {
					t.Fatalf("legacy io not mapped: %+v", d)
				}
			case "new":
				if d.CPU.UsagePct != 3.2 || len(d.Procs) != 1 || d.Procs[0].PID != 8 {
					t.Fatalf("detail not mapped: %+v", d)
				}
			}
		})
	}
}
