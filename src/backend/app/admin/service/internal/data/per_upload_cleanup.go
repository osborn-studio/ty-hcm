// 到期或已归单的暂存件先在库内撤用，再按专属前缀对账清理。
package data

import (
	"context"

	"go-wind-admin/app/admin/service/internal/cleanup"
	"go-wind-admin/app/admin/service/internal/data/ent"
	part "go-wind-admin/app/admin/service/internal/data/ent/hcmperpart"
	up "go-wind-admin/app/admin/service/internal/data/ent/hcmperupload"
	"go-wind-admin/app/admin/service/internal/perstore"
)

// Sweep 按企业分页。返回零表示本轮到尾，下轮从头重扫已清对象以捕获迟到写。
func (r UploadRepo) Sweep(ctx context.Context, tenant, after int64) (int64, error) {
	if tenant <= 0 || after < 0 || r.Store.DB == nil || r.Store.Keys == nil || r.Store.Keys.tenant != tenant {
		return 0, errSecret
	}
	ids, err := r.closeDue(ctx, tenant, after)
	if err != nil || len(ids) == 0 {
		return 0, err
	}
	// 仅数据库提交已确认的封闭集合允许外删，未成功时不得标记已清。
	if perstore.SweepParts(tenant, ids) != nil {
		return 0, errSecret
	}
	err = r.Store.DB.HcmPerPart.Update().Where(part.TenantID(tenant), part.UploadIDIn(ids...), part.State("CLOSED")).
		SetState("PURGED").AddVersion(1).Exec(ctx)
	if err != nil {
		return 0, errSecret
	}
	return ids[len(ids)-1], nil
}

// closeDue 合件和清理共用上传行锁，不能改变已归单回执。
func (r UploadRepo) closeDue(ctx context.Context, tenant, after int64) ([]int64, error) {
	tx, err := r.Store.DB.Tx(ctx)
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
		return nil, errSecret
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
