// 离职交接按实际管理员资格链复核受影响账套的全部当前和预约时段。
package adminscope

import (
	"context"
	"go-wind-admin/app/admin/service/internal/continuity"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"time"
)

// Removal 只移除明确属于本次雇佣的角色分配。
type Removal struct {
	Tenant uint32    // 企业
	Book   int64     // 原账套
	At     time.Time // 核验时刻
	IDs    []int64   // 将被撤去的授权
}

// Covered 基于同一事务内一次读取的资格链计算前后覆盖。
func (r Removal) Covered(ctx context.Context, db *ent.Client) (bool, error) {
	t := &timeline{db: db, tenantID: r.Tenant, at: r.At}
	before, err := t.run(ctx)
	if err != nil {
		return false, err
	}
	return r.retained(t, before), nil
}

// retained 排除对应资格链后，对照所有时段核验接替。
func (r Removal) retained(t *timeline, before []continuity.Window) bool {
	remove := map[int64]bool{}
	for _, id := range r.IDs {
		remove[id] = true
	}
	var kept []timelineChain
	// 同一账号有独立链时仍保留该段。
	for _, c := range t.chains {
		if !remove[c.assignment.ID] {
			kept = append(kept, c)
		}
	}
	if len(kept) == len(t.chains) {
		return true
	}
	t.chains = kept
	scope := continuity.Scope{TenantID: r.Tenant, Key: bookKey(r.Book)}
	return continuity.CanChange(scope, r.At, before, t.resolve())
}
