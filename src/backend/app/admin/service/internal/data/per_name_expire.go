// 变更原单身份资料时在同一事务先收回旧核查资格，再提升查重代次。
package data

import (
	"context"
	"go-wind-admin/app/admin/service/internal/data/ent"
	d "go-wind-admin/app/admin/service/internal/data/ent/hcmperdocket"
	r "go-wind-admin/app/admin/service/internal/data/ent/hcmperreview"
	p "go-wind-admin/app/admin/service/internal/data/ent/hcmpertaskpool"
	"go-wind-admin/app/admin/service/internal/perstore"
	"time"
)

// expireNames 本人填写已核实原单版本，按同一版取得改动前的组代。
func (w SelfWrite) expireNames(ctx context.Context, tx *ent.Tx) error {
	s, k := w.Session, w.Target
	row, err := tx.HcmPerDocket.Query().Where(d.TenantID(int64(s.Tenant)), d.BookID(s.Book), d.CaseID(s.Case), d.RevisionID(k.Revision),
		d.Version(k.Version), d.FillEpoch(k.Epoch)).ForUpdate().Only(ctx)
	if err != nil {
		return err
	}
	return invalidateDocketNames(ctx, tx, row, w.At)
}

// invalidateDocketNames 包含已核完且没有未结来源的整组，只修改旧组状态，不清意见或证据。
func invalidateDocketNames(ctx context.Context, tx *ent.Tx, row *ent.HcmPerDocket, at time.Time) error {
	ids, err := tx.HcmPerReview.Query().Where(r.TenantID(row.TenantID), r.BookID(row.BookID), r.RevisionID(row.RevisionID),
		r.Kind("NAME"), r.StateNEQ("INVALID"), r.MatchEpoch(row.MatchEpoch)).Order(r.ByID()).ForUpdate().IDs(ctx)
	if err != nil || len(ids) == 0 {
		return err
	}
	old := perstore.CandidateSet{Tenant: row.TenantID, Book: row.BookID}
	if err = invalidateReviews(ctx, tx, old, ids); err != nil {
		return err
	}
	// 已关闭的来源不能再写一次，原核看记录由组代和旧来源共同隔开。
	return tx.HcmPerTaskPool.Update().Where(p.TenantID(row.TenantID), p.BookID(row.BookID), p.ReviewIDIn(ids...), p.ClosedAtIsNil()).
		SetClosedAt(at).SetUpdatedAt(at).AddVersion(1).Exec(ctx)
}
