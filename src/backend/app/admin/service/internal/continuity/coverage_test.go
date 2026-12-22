// 从公开接口交叉核对任意六段管理时间，避免只覆盖首次缺口。
package continuity_test

import (
	"go-wind-admin/app/admin/service/internal/continuity"
	"testing"
	"time"
)

// TestCoverageMatrix 用时间网格上的集合包含关系独立核验 4096 种前后组合。
func TestCoverageMatrix(t *testing.T) {
	at := time.Date(2026, 12, 17, 0, 0, 0, 0, time.UTC)
	scope := continuity.Scope{TenantID: 1, Key: "management"}
	// 覆盖所有次序，含旧缺口之后的另一段有效授权。
	for before := range 64 {
		old := windows(before, at)
		for after := range 64 {
			// 时刻 0 需始终有管理员，且原有有效格子不可丢失。
			want := before&1 != 0 && before&^after == 0
			if got := continuity.CanChange(scope, at, old, windows(after, at)); got != want {
				t.Fatalf("变更前 %06b，变更后 %06b，实际允许 %t", before, after, got)
			}
		}
	}
}

// windows 每个有效小时由独立成员覆盖，故意逆序输入。
func windows(mask int, at time.Time) []continuity.Window {
	var items []continuity.Window
	for i := 5; i >= 0; i-- {
		// 未授权的时间格保留空白。
		if mask&(1<<i) == 0 {
			continue
		}
		start := at.Add(time.Duration(i) * time.Hour)
		items = append(items, continuity.Window{TenantID: 1, Scope: "management", UserID: uint32(i + 1), Start: start, End: start.Add(time.Hour)})
	}
	return items
}
