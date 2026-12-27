// 资料仓储仅提供依赖错误，边界负责向名册导出方返回固定的不可用状态。
package service

import (
	"testing"

	"go-wind-admin/app/admin/service/internal/perstore"
)

// TestPER0064ExportVaultStatus 未装入手机密封器不得回退、放行或暴露内部原因。
func TestPER0064ExportVaultStatus(t *testing.T) {
	e := personnelStatus(perstore.ErrVaultUnavailable)
	if e.Code != 503 || e.Reason != "PER_UNAVAILABLE" {
		t.Fatal("手机密封器未注入时应停办")
	}
}
