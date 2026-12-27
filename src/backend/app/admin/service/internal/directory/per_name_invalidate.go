// 候选变化回收旧组及其所有未关闭的核对来源，不重写已作出的结论。
package directory

import (
	"context"

	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/data/ent"
	d "go-wind-admin/app/admin/service/internal/data/ent/hcmperdocket"
	p "go-wind-admin/app/admin/service/internal/data/ent/hcmpertaskpool"
	"go-wind-admin/app/admin/service/internal/roles"
)

// InvalidateChanged 由持有原命令的服务单独办理，不能在被拒绝的核对事务里局部提交。
func (q NameReview) InvalidateChanged(ctx context.Context, tx *ent.Tx) error {
	t, err := q.lockGroup(ctx, tx)
	if err != nil {
		return err
	}
	if err = q.currentGroup(t); err != nil {
		return err
	}
	// 系统仅在完整候选确有变化时核销，不借用已关闭的个人来源。
	changed, err := q.changed(t)
	if err != nil {
		return err
	}
	row := t.owners.docket
	if !changed || row.RootCaseID != row.CaseID {
		return roles.ErrConflict
	}
	return q.expireGroup(ctx, tx, row)
}

// expireGroup 核查作废、全组关池与原单升代不可拆开提交。
func (q NameReview) expireGroup(ctx context.Context, tx *ent.Tx, row *ent.HcmPerDocket) error {
	ids, err := data.ExpireNameReviews(ctx, tx, q.Command.Set)
	if err != nil {
		return err
	}
	at := q.Operator.At
	if err = tx.HcmPerTaskPool.Update().Where(p.TenantID(row.TenantID), p.BookID(row.BookID), p.ReviewIDIn(ids...), p.ClosedAtIsNil()).
		SetClosedAt(at).SetUpdatedAt(at).AddVersion(1).Exec(ctx); err != nil {
		return err
	}
	return tx.HcmPerDocket.UpdateOne(row).Where(d.Version(row.Version), d.MatchEpoch(q.Command.Set.Epoch)).
		AddMatchEpoch(1).AddVersion(1).SetUpdatedAt(at).Exec(ctx)
}
