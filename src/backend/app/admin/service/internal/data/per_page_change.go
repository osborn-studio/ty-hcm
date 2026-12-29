// 人员更正的当次新值和原因只在已核准的审批事务内读取。
package data

import (
	"context"
	"go-wind-admin/app/admin/service/internal/data/ent"
	u "go-wind-admin/app/admin/service/internal/data/ent/hcmperretention"
	s "go-wind-admin/app/admin/service/internal/data/ent/hcmpersecret"
	"go-wind-admin/app/admin/service/internal/roles"
	"strings"
)

// ProfileComparison 由原修订和当前候选组构建，不接受外部提交的用途。
type ProfileComparison struct {
	ReadReason bool              // 意见可读
	Doc        *ent.HcmPerDocket // 当前在办更正
	Field      string            // NAME 或 ID
	Value      int64             // 新值
	Reason     int64             // 独立原因
	User       int64             // 实际查看人
	Binding    int64             // 当前绑定
	Digest     string            // 查看范围摘要
}

// CompareProposal 新值与原因必须同一次受理且同一人员。
func (r SecretRepo) CompareProposal(ctx context.Context, tx *ent.Tx, q ProfileComparison) (string, string, error) {
	d := q.Doc
	if d == nil || d.PersonID == nil || d.Kind != "IDENTITY" || q.Field != "NAME" && q.Field != "ID" || r.Keys == nil {
		return "", "", roles.ErrForbidden
	}
	rows, err := tx.HcmPerSecret.Query().Where(s.TenantID(d.TenantID), s.PersonID(*d.PersonID), s.IDIn(q.Value, q.Reason), s.PurgedAtIsNil(), s.EraseState("OPEN"), s.CipherNotNil()).Order(ent.Asc(s.FieldID)).ForShare().All(ctx)
	if err != nil || len(rows) != 2 {
		return "", "", roles.ErrConflict
	}
	// 两项均须以修订冻结的独立编号和用途查验。
	value, reason := rows[0], rows[1]
	if value.ID != q.Value {
		value, reason = reason, value
	}
	if value.Item != q.Field || reason.Item != "REASON" || value.CommandID == nil || !viewID(reason.CommandID, *value.CommandID) {
		return "", "", roles.ErrConflict
	}
	return r.proposalText(ctx, tx, q, [2]*ent.HcmPerSecret{value, reason})
}

// proposalText 未获审批意见权时不解封原因。
func (r SecretRepo) proposalText(ctx context.Context, tx *ent.Tx, q ProfileComparison, rows [2]*ent.HcmPerSecret) (string, string, error) {
	next, err := r.readProposal(ctx, tx, q, rows[0])
	if !q.ReadReason {
		return next, "", err
	}
	if err != nil {
		return "", "", err
	}
	note, err := r.readProposal(ctx, tx, q, rows[1])
	if err != nil {
		return "", "", err
	}
	return next, note, nil
}

// readProposal 原件必须单独核看，文字查阅日志不能作为已经展示原件的凭证。
func (r SecretRepo) readProposal(ctx context.Context, tx *ent.Tx, q ProfileComparison, row *ent.HcmPerSecret) (string, error) {
	scope := "profile/change/" + strings.ToLower(q.Field)
	if row.Item == "REASON" {
		scope += "/reason"
	}
	req := SecretRead{Ref: reference(row), Book: q.Doc.BookID, Scope: scope, User: q.User, Binding: q.Binding, Purpose: "DETAIL"}
	// 未采用的申请尚无现行资料版，只认同一受理人、同一更正用途的独立记录。
	use, err := tx.HcmPerRetention.Query().Where(u.TenantID(row.TenantID), u.BookID(req.Book), u.SecretID(row.ID), u.ScopeKey(scope),
		u.State("OPEN"), u.ClosedAtIsNil(), u.ProfileIDIsNil(), u.EmploymentIDIsNil(), u.CaseIDIsNil()).ForShare().Only(ctx)
	if err != nil || !usable(use) || use.SubjectKey == nil || *use.SubjectKey != q.Doc.SubjectKey || use.CompanyKey == nil || *use.CompanyKey != q.Doc.CompanyKey {
		return "", roles.ErrForbidden
	}
	targetGuard(tx, use)
	// 所有明文均在本次办理授权范围内逐项留痕。
	v, err := r.rosterValue(ctx, tx, delivery{row: row, request: req, scope: q.Digest}, use)
	defer clear(v)
	return string(v), err
}
