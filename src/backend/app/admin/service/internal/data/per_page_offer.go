// 员工安排只沿原单密封引用读取，复用实际送审与原件核验规则。
package data

import (
	"context"
	"go-wind-admin/app/admin/service/internal/data/ent"
	r "go-wind-admin/app/admin/service/internal/data/ent/hcmperreview"
	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/app/admin/service/internal/roles"
)

// ReviewOffer 由调用方先按动作和字段裁剪允许项，读取密封安排时留痕。
func (e SelfEntry) ReviewOffer(ctx context.Context, tx *ent.Tx, store SecretRepo, binding int64) (per.IssueTerms, error) {
	id, err := e.offerRef()
	if err != nil {
		return per.IssueTerms{}, err
	}
	v, err := (EntryCapacity{Doc: e.Row, Offer: id}).Approved(ctx, tx, store)
	if err != nil {
		return per.IssueTerms{}, err
	}
	q := EntryUnsealQuery{Docket: e.Row}
	err = q.logReview(ctx, tx, map[int64]string{id: "OFFER"}, reviewReader{int64(store.Session.UserID), binding})
	return v, err
}

// ReviewSalary 在入职单详情点「查看」时先记一条工资查看，再交出原单核准的金额。没有金额时按资料已变处理。
func (e SelfEntry) ReviewSalary(ctx context.Context, tx *ent.Tx, store SecretRepo, binding int64) (string, error) {
	id, err := e.offerRef()
	if err != nil {
		return "", err
	}
	v, err := (EntryCapacity{Doc: e.Row, Offer: id}).Approved(ctx, tx, store)
	if err != nil {
		return "", err
	}
	if v.Arrangement.PayAmount == "" {
		return "", roles.ErrConflict
	}
	q := EntryUnsealQuery{Docket: e.Row}
	// 记录没有写成就不交出金额。
	if err = q.logReview(ctx, tx, map[int64]string{id: "SALARY"}, reviewReader{int64(store.Session.UserID), binding}); err != nil {
		return "", err
	}
	return v.Arrangement.PayAmount, nil
}

// BankVerified 只以本修订三项已核对的原件依据给出结果。
func BankVerified(ctx context.Context, tx *ent.Tx, d *ent.HcmPerDocket) (bool, error) {
	rows, err := tx.HcmPerReview.Query().Where(r.TenantID(d.TenantID), r.BookID(d.BookID), r.RevisionID(d.RevisionID), r.Kind("FIELD"), r.State("PASSED")).All(ctx)
	if err != nil || d.EffectiveOn == nil {
		return false, err
	}
	return modernPhotos(d, rows), nil
}
