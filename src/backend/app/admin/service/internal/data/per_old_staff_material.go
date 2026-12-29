// 无档原册按独立核对案计期，不赋予资料更正或在职名单查看权。
package data

import (
	"context"

	"go-wind-admin/app/admin/service/internal/data/ent"
	sc "go-wind-admin/app/admin/service/internal/data/ent/hcmpersecret"
	"go-wind-admin/app/admin/service/internal/roles"
)

const (
	OldStaffNote  = "old-staff/reason" // 本人核实说明
	OldStaffProof = "old-staff/proof"  // 归单证明
)

// OldStaffReason 核对人只能查看本案当前核实说明，读取计期及留痕与核卡意见一致。
func (s SecretRepo) OldStaffReason(ctx context.Context, tx *ent.Tx, q SecretRead, use SecretUse) (string, error) {
	if q.Ref.Tenant != int64(s.Session.TenantID) || q.Book != s.Session.BookID || q.Scope != OldStaffNote || q.User != int64(s.Session.UserID) {
		return "", roles.ErrForbidden
	}
	row, err := tx.HcmPerSecret.Query().Where(sc.ID(q.Ref.ID), sc.TenantID(q.Ref.Tenant), sc.Item("REASON"), sc.CommandID(use.Command),
		sc.CaseID(use.Case), sc.EraseState("OPEN"), sc.EraseEpoch(0), sc.PurgedAtIsNil(), sc.CipherNotNil()).ForShare().Only(ctx)
	if err != nil {
		return "", roles.ErrForbidden
	}
	q.Ref = reference(row)
	return s.opinionBody(ctx, tx, delivery{request: q, row: row, scope: sumText([]byte(use.Scope))})
}

// OldStaffOffer 原核对人只能查看证明，发单安排另按原经办和本案命令核验。
func (s SecretRepo) OldStaffOffer(ctx context.Context, tx *ent.Tx, doc *ent.HcmPerDocket, ref SecretUse) (string, error) {
	if doc.Kind != "OLD_STAFF" || doc.OwnerMember != int64(s.Session.MembershipID) || doc.TenantID != int64(s.Session.TenantID) || doc.BookID != s.Session.BookID || ref.Scope != "old-staff/offer" {
		return "", roles.ErrForbidden
	}
	row, err := tx.HcmPerSecret.Query().Where(sc.TenantID(doc.TenantID), sc.Item("OFFER"), sc.CommandID(ref.Command), sc.CaseID(doc.CaseID), sc.EraseState("OPEN"), sc.EraseEpoch(0), sc.PurgedAtIsNil(), sc.CipherNotNil()).ForShare().Only(ctx)
	if err != nil {
		return "", roles.ErrForbidden
	}
	// 读取及留痕沿用原号核实说明的受控用途。
	q := SecretRead{Ref: reference(row), Book: doc.BookID, Scope: ref.Scope, User: int64(s.Session.UserID), Binding: doc.OwnerBindingID, Purpose: "DETAIL"}
	return s.opinionBody(ctx, tx, delivery{request: q, row: row, scope: sumText([]byte(ref.Scope))})
}
