// 代录接手以原单当前负责人和同一办理代的实际接手为准。
package data

import (
	"context"
	"encoding/json"
	"go-wind-admin/app/admin/service/internal/data/ent"
	h "go-wind-admin/app/admin/service/internal/data/ent/hcmperinvolvement"
	"go-wind-admin/app/admin/service/internal/roles"
)

// transferred 原代录人以外的办理人必须是刚核实的当前接手者，不能只换身份键。
func (q EntryReviewCommand) transferred(ctx context.Context, tx *ent.Tx, original int64) error {
	if q.Binding == original {
		return nil
	}
	ok, err := tx.HcmPerInvolvement.Query().Where(h.TenantID(q.Tenant), h.BookID(q.Book), h.CaseID(q.Target.Case),
		h.RoleCode("TAKEOVER"), h.OwnerEpoch(q.OwnerEpoch), h.RoleBindingID(q.Binding), h.RoleMemberID(q.Member), h.RolePersonKey(q.Actor)).Exist(ctx)
	if err == nil && !ok {
		return roles.ErrForbidden
	}
	return err
}

// rememberProxy 每次写入单独记录实际代录人和委托人，字段只保留受控引用。
func (q EntryReviewCommand) rememberProxy(ctx context.Context, tx *ent.Tx, f *EntryForm) error {
	basis, err := json.Marshal([]any{q.Target, q.OwnerEpoch, f.Content.ProxyBy, f.Content.Reason, q.Values, q.Checked})
	if err != nil {
		return err
	}
	ev := tx.HcmPerEvidence.Create().SetTenantID(q.Tenant).SetBookID(q.Book).SetRevisionID(q.Target.Revision).
		SetCommandID(q.Command).SetEventKey(q.Action).SetEdition(q.Target.Version).SetBasis(basis).SetDigest(sumText(basis)).
		SetActorKey(q.Actor).SetMemberID(q.Member).SetBindingID(q.Binding)
	if q.Principal != "" {
		ev.SetPrincipalKey(q.Principal)
	}
	return ev.Exec(ctx)
}
