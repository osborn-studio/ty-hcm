// B2 独立验收库不能覆盖已有组织演示、恢复及自动化目标。
package localdb

import (
	"go-wind-admin/app/admin/service/internal/uxisolation"
	"testing"
)

// TestPERAccessAutomationTarget 专用端口只用于本计划空白库。
func TestPERAccessAutomationTarget(t *testing.T) {
	const raw = "postgres://127.0.0.1:45488/plat_test?sslmode=disable"
	for _, purpose := range []string{"demo", "automation", "restore"} {
		if uxisolation.ValidateTarget(raw, purpose) == nil {
			t.Fatal("专库不能覆盖既有用途")
		}
	}
	// 受控端口和显式用途必须同时命中。
	if err := uxisolation.ValidateTarget(raw, "per-126275"); err != nil {
		t.Fatal(err)
	}
	for _, bad := range []string{"127.0.0.1:55488/plat_test", "127.0.0.1:45488/plat_dev", "localhost:45488/plat_test",
		"127.0.0.1:45488/plat_test?options=unsafe", "127.0.0.1:45488/%70lat_test"} {
		if uxisolation.ValidateTarget("postgres://"+bad, "per-126275") == nil {
			t.Fatal("未拒绝错误目标")
		}
	}
}
