// 组织结构变更必须在企业锁内检查生效日以后仍会引用该分支的任职和已批准入职。
package directory

import (
	"context"

	"go-wind-admin/app/admin/service/internal/data/ent"
)

// PersonnelChange 组织或岗位调整经当前企业授权后，由调用方给出受影响的实际组织。
type PersonnelChange struct {
	Tenant   int64   // 企业锁对应的企业
	Units    []int64 // 调整的完整组织分支
	Position string  // 停用或移动的岗位，空表示整个组织
	Day      string  // 调整日
}

// CheckPersonnelChange 在已持有企业控制行的事务内调用。草稿、待生效预约和实占均不能跳过。
func CheckPersonnelChange(ctx context.Context, tx *ent.Tx, q PersonnelChange) error {
	if tx == nil || q.Tenant < 1 || len(q.Units) == 0 {
		return ErrConflict
	}
	x := personnelImpact{tx: tx, tenant: q.Tenant, units: q.Units, position: q.Position}
	if !x.docketsClear(ctx) {
		if x.position != "" {
			return ErrPersonnelInUse
		}
		return ErrConflict
	}
	return x.check(ctx, q.Day)
}

// unassigned 成员账号和人事任职分属不同模型，不可用平台账号数量推断。
func (h *orgHistory) unassigned(ctx context.Context, ids map[uint32]bool, day string) bool {
	x := personnelImpact{tx: h.Tx, tenant: int64(h.Actor.TenantID)}
	for id := range ids {
		x.units = append(x.units, int64(id))
	}
	return CheckPersonnelChange(ctx, h.Tx, PersonnelChange{Tenant: x.tenant, Units: x.units, Day: day}) == nil
}
