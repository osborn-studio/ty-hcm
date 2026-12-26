// 组织结构变更必须在企业锁内检查生效日以后仍会引用该分支的任职和已批准入职。
package directory

import "context"

// unassigned 成员账号和人事任职分属不同模型，不可用平台账号数量推断。
func (h *orgHistory) unassigned(ctx context.Context, ids map[uint32]bool, day string) bool {
	x := personnelImpact{tx: h.Tx, tenant: int64(h.Actor.TenantID)}
	for id := range ids {
		x.units = append(x.units, int64(id))
	}
	return x.docketsClear(ctx) && x.check(ctx, day) == nil
}
