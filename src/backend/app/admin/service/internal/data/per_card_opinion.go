// 本代换卡意见回读沿用逐份用途、保留期和查阅留痕。
package data

import (
	"context"
	"fmt"

	"go-wind-admin/app/admin/service/internal/data/ent"
	sc "go-wind-admin/app/admin/service/internal/data/ent/hcmpersecret"
	"go-wind-admin/app/admin/service/internal/roles"
)

// CardOpinionScope 与经办申请换卡原因分离。
const CardOpinionScope = "card/review"

// CardOpinionRead 由持有企业锁的当前资料会话传入。
type CardOpinionRead struct {
	Person  int64             // 员工
	Binding int64             // 查阅人当前绑定
	Review  *ent.HcmPerReview // 已验权的本代结论
}

// valid 限定当前账套、结论、核对命令和说明定位。
func (q CardOpinionRead) valid(s SecretRepo) bool {
	r := q.Review
	return s.Keys != nil && r != nil && r.Kind == "CARD" && r.ReasonRef != nil && r.ProofID != nil && r.CheckCommandID != nil && r.BookID == s.Session.BookID && r.TenantID == int64(s.Session.TenantID)
}

// CardOpinion 核实证据与结论同源，正文只在查阅记录提交后交给调用者。
func (s SecretRepo) CardOpinion(ctx context.Context, tx *ent.Tx, q CardOpinionRead) (string, error) {
	r := q.Review
	if !q.valid(s) {
		return "", roles.ErrForbidden
	}
	proof, err := tx.HcmPerEvidence.Get(ctx, *r.ProofID)
	if err != nil || proof.ReasonRef == nil || *proof.ReasonRef != *r.ReasonRef || proof.CommandID != *r.CheckCommandID || proof.RevisionID != r.RevisionID ||
		proof.EventKey != fmt.Sprintf("card/%d/%d", r.ID, r.Generation) || proof.TenantID != r.TenantID || proof.BookID != r.BookID {
		return "", roles.ErrForbidden
	}
	// 退回与通过都仅允许同次核对命令的意见，不读取经办理由或其他原件。
	row, err := tx.HcmPerSecret.Query().Where(sc.ID(*r.ReasonRef), sc.TenantID(r.TenantID), sc.Item("REASON"), sc.PersonID(q.Person), sc.CommandID(*r.CheckCommandID),
		sc.CaseIDNotNil(), sc.EraseState("OPEN"), sc.EraseEpoch(0), sc.PurgedAtIsNil(), sc.CipherNotNil()).ForShare().Only(ctx)
	if err != nil {
		return "", roles.ErrForbidden
	}
	read := SecretRead{Ref: reference(row), Book: r.BookID, Scope: CardOpinionScope, User: int64(s.Session.UserID), Binding: q.Binding, Purpose: "DETAIL"}
	return s.opinionBody(ctx, tx, delivery{request: read, row: row, scope: r.BasisDigest})
}

// opinionBody 资料仍在允许期限内且查阅留痕成功才可回看。
func (s SecretRepo) opinionBody(ctx context.Context, tx *ent.Tx, d delivery) (string, error) {
	u, err := s.Uses.current(ctx, tx, d.request)
	if err != nil || !usable(u) || !viewID(u.CaseID, *d.row.CaseID) {
		return "", roles.ErrForbidden
	}
	body, err := s.Keys.verify(d.row)
	defer clear(body)
	if err != nil {
		return "", roles.ErrForbidden
	}
	if err = d.grant(ctx, tx); err != nil {
		return "", err
	}
	return string(body), nil
}
