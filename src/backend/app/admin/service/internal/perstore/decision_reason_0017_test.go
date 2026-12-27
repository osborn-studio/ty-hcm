// 处置原因的权限和依赖错误都必须在任何数据库操作前返回。
package perstore

import (
	"context"
	"errors"
	"testing"

	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/flow"
)

// TestPER0017ReasonDependency 不传事务，确保拒绝路径连读库都不会尝试。
func TestPER0017ReasonDependency(t *testing.T) {
	cmd := &ent.HcmCommand{TenantID: 1, ID: 7}
	// 未装配或显式空值均为依赖异常，错误文字固定，不带原因、企业或密钥。
	for _, ctx := range []context.Context{t.Context(), WithPersonnelVault(t.Context(), nil)} {
		id, err := RecordReason(ctx, nil, cmd, "合成的离职争议说明")
		var biz flow.BizException
		if id != 0 || !errors.Is(err, ErrVaultUnavailable) || errors.As(err, &biz) || err.Error() != "人员资料密封服务暂不可用" {
			t.Fatal("缺少密封器未按独立依赖异常拒绝")
		}
		// 无权时两种装配都不能探知密封器状态。独立安全审计在事务回滚后由入口写入。
		id, err = RecordReason(ctx, nil, cmd, "")
		if id != 0 || !errors.Is(err, flow.ErrForbidden) || errors.Is(err, ErrVaultUnavailable) {
			t.Fatal("无权写入被错误归为服务故障")
		}
	}
}
