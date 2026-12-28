// 混件是否仍需接办只能由持锁复核方回答，调度方不得凭用途状态推断。
package data

import (
	"context"

	"go-wind-admin/app/admin/service/internal/cleanup"
	"go-wind-admin/app/admin/service/internal/per"
)

// MixedDue 锁内重算是否仍有未拆清的整件，供调度方决定是否派单；不写投递也不改状态。
func (r PurgeRepo) MixedDue(ctx context.Context, ref SecretRef) (bool, error) {
	if ref.Tenant <= 0 || ref.ID <= 0 || ref.UID == "" || ref.Item == "" {
		return false, errSecret
	}
	k := per.PurgeKey{Tenant: ref.Tenant, ID: ref.ID, UID: ref.UID, Item: ref.Item}
	if r.WithLock == nil {
		return r.mixedDueRef(ctx, k, ref.Version)
	}
	out := false
	err := r.WithLock(ctx, k, func(c context.Context) error {
		var inner error
		out, inner = r.mixedDueRef(c, k, ref.Version)
		return inner
	})
	return out && err == nil, err
}

// mixedDueRef 未拆清且仍封闭的整件才需要原经办部门接办。
func (r PurgeRepo) mixedDueRef(ctx context.Context, k per.PurgeKey, version int64) (bool, error) {
	p, err := r.locked(ctx, k)
	if err != nil {
		return false, err
	}
	defer cleanup.Finish(p.Rollback)
	if p.row.Version != version || p.row.ObjectKey != nil && r.WithLock == nil || p.row.EraseState != "OPEN" {
		return false, errSecret
	}
	// 先区分证据缺口和仍需撤用，待处理错误必须原样传回。
	plan, err := p.inspect(ctx)
	if err != nil {
		return false, err
	}
	if len(plan.revoke) > 0 {
		return false, errSecret
	}
	return plan.mixed, nil
}
