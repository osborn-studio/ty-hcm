// 到期或已归单的暂存件先在库内撤用，再按专属前缀对账清理。
package data

import (
	"context"
	"time"

	"go-wind-admin/app/admin/service/internal/cleanup"
	"go-wind-admin/app/admin/service/internal/data/ent"
	part "go-wind-admin/app/admin/service/internal/data/ent/hcmperpart"
	up "go-wind-admin/app/admin/service/internal/data/ent/hcmperupload"
	"go-wind-admin/app/admin/service/internal/perstore"
)

// At 指定调度方的判定时点，未设置时使用服务端当前时刻。
func (r UploadRepo) At(at time.Time) UploadRepo {
	if !at.IsZero() {
		r.now = func() time.Time { return at }
	}
	return r
}

// Sweep 返回下页起点，失败时只供续扫，不能作为已清回执。无错误且游标为零才表示到尾。
func (r UploadRepo) Sweep(ctx context.Context, tenant, after int64) (int64, error) {
	if tenant <= 0 || after < 0 || r.Store.DB == nil || r.Store.Keys == nil || r.Store.Keys.tenant != tenant {
		return 0, errSecret
	}
	// 仍在原删除互斥内封闭、外删和回填，进度只来自锁内实际选中的上传行。
	var next int64
	err := r.Store.Jobs.withParts(ctx, tenant, func(c context.Context) error {
		var failure error
		next, failure = r.sweep(c, tenant, after)
		return failure
	})
	return next, err
}

// withPartArea 与外删使用同一互斥，取锁或回调失败时不返回业务结果。
func withPartArea[T any](ctx context.Context, store SecretRepo, tenant int64, run func(context.Context) (T, error)) (T, error) {
	var out, zero T
	if store.Keys == nil || tenant != store.Keys.tenant {
		return zero, errSecret
	}
	err := store.Jobs.withParts(ctx, tenant, func(c context.Context) error {
		var inner error
		out, inner = run(c)
		return inner
	})
	if err != nil {
		return zero, err
	}
	return out, nil
}

// withParts 必须先取得删除互斥，覆盖封闭、实际删除和独立回填。
func (j MaterialJobs) withParts(ctx context.Context, tenant int64, run func(context.Context) error) error {
	if j.WithParts == nil {
		return errSecret
	}
	result := errSecret
	err := j.WithParts(ctx, tenant, func(c context.Context) error { result = run(c); return result })
	if err != nil {
		return err
	}
	return result
}

// sweep 未确认封闭提交时不删除，回填失败仍可按原前缀查证。
func (r UploadRepo) sweep(ctx context.Context, tenant, after int64) (int64, error) {
	ids, err := r.closeDue(ctx, tenant, after)
	if len(ids) == 0 {
		return 0, err
	}
	last := ids[len(ids)-1]
	// 仅数据库提交已确认的封闭集合允许外删，未成功时不得标记已清。
	if err != nil {
		return last, errSecret
	}
	// 同页成功项独立回填，外删失败项仍然封闭，扫尾回绕后再试。
	cleared, failure := perstore.SweepPartPage(tenant, ids)
	if len(cleared) != 0 && r.confirmSweep(ctx, tenant, cleared) != nil {
		return last, errSecret
	}
	if failure != nil {
		return last, errSecret
	}
	return last, nil
}

// confirmSweep 删除后重新取得同一类任务锁才能更新已封闭分块。
func (r UploadRepo) confirmSweep(ctx context.Context, tenant int64, ids []int64) error {
	tx, err := r.sweepTx(ctx, tenant)
	if err != nil {
		return err
	}
	defer cleanup.Finish(tx.Rollback)
	err = tx.HcmPerPart.Update().Where(part.TenantID(tenant), part.UploadIDIn(ids...), part.State("CLOSED")).
		SetState("PURGED").AddVersion(1).Exec(ctx)
	if err != nil {
		return err
	}
	return tx.Commit()
}

// closeDue 合件和清理共用上传行锁，不能改变已归单回执。
func (r UploadRepo) closeDue(ctx context.Context, tenant, after int64) ([]int64, error) {
	tx, err := r.sweepTx(ctx, tenant)
	if err != nil {
		return nil, errSecret
	}
	defer cleanup.Finish(tx.Rollback)
	// 包含从未写入任何分块的断点和已见过清除回执的尝试。
	ids, err := tx.HcmPerUpload.Query().Where(up.TenantID(tenant), up.IDGT(after),
		up.Or(up.StateIn("EXPIRED", "ATTACHED"), up.And(up.State("RECEIVING"), up.DeadlineLTE(r.clock())))).
		Order(up.ByID()).Limit(100).ForUpdate().IDs(ctx)
	if err != nil || len(ids) == 0 {
		return nil, err
	}
	if sealParts(ctx, tx, tenant, ids) != nil || tx.Commit() != nil {
		return ids, errSecret
	}
	return ids, nil
}

// sealParts 批量封闭选中的未归单上传及全部尚未封闭分块。
func sealParts(ctx context.Context, tx *ent.Tx, tenant int64, ids []int64) error {
	err := tx.HcmPerUpload.Update().Where(up.TenantID(tenant), up.IDIn(ids...), up.State("RECEIVING")).
		SetState("EXPIRED").AddVersion(1).Exec(ctx)
	if err != nil {
		return errSecret
	}
	return tx.HcmPerPart.Update().Where(part.TenantID(tenant), part.UploadIDIn(ids...), part.StateIn("PENDING", "READY")).
		SetState("CLOSED").AddVersion(1).Exec(ctx)
}

// sweepTx 两次自管事务均须由真实清理任务发起。
func (r UploadRepo) sweepTx(ctx context.Context, tenant int64) (*ent.Tx, error) {
	tx, err := r.Store.DB.Tx(ctx)
	if err != nil {
		return nil, err
	}
	if err = lockScheduled(ctx, tx, tenant, jobSource[int64]{tenant, r.Store.Jobs.Sweep}); err != nil {
		cleanup.Finish(tx.Rollback)
		return nil, errSecret
	}
	return tx, nil
}
