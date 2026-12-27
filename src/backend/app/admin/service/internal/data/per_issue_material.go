// 密封前从本次已获准并完成开户的登记、写入中的本人入口和通知反查真正受理号。
package data

import (
	"context"
	"fmt"
	"go-wind-admin/app/admin/service/internal/data/ent"
	n "go-wind-admin/app/admin/service/internal/data/ent/hcmperdelivery"
	a "go-wind-admin/app/admin/service/internal/data/ent/hcmperentryaccess"
	r "go-wind-admin/app/admin/service/internal/data/ent/hcmperregistration"
	"go-wind-admin/app/admin/service/internal/roles"
)

// IssueUse 登记输入未分配的账号和受理号在原命令内确定，绝不以页面预填的命令号写用途。
func (v EntryRegistration) IssueUse(ctx context.Context, tx *ent.Tx, id int64) (SecretUse, error) {
	c, err := tx.HcmCase.Get(ctx, id)
	if err != nil || !v.issueCase(c) {
		return SecretUse{}, roles.ErrConflict
	}
	reg, err := tx.HcmPerRegistration.Query().Where(r.TenantID(c.TenantID), r.IssueBookID(c.BookID), r.CaseID(id), r.RegKey(v.Key),
		r.SubjectKey(v.Subject), r.BodyDigest(v.BodyDigest), r.ScopeDigest(v.ScopeDigest), r.CompanyKey(c.CompanyKey)).Only(ctx)
	if err != nil {
		return SecretUse{}, roles.ErrConflict
	}
	entry, err := tx.HcmPerEntryAccess.Query().Where(a.TenantID(c.TenantID), a.BookID(c.BookID), a.CaseID(id), a.RegistrationID(reg.ID), a.StateNEQ("INVALID")).Only(ctx)
	if err != nil {
		return SecretUse{}, roles.ErrConflict
	}
	// 只认当前入口本次的通知依据，不借同一账套其他办理人的受理号。
	ref := fmt.Sprintf("entry:%d", entry.ID)
	row, err := tx.HcmPerDelivery.Query().Where(n.TenantID(c.TenantID), n.BookID(c.BookID), n.Kind("NOTIFY"),
		n.InstructionKey(ref), n.TargetRef(ref), n.PayloadDigest(v.BodyDigest), n.State("PENDING")).Only(ctx)
	if err != nil || v.Command != 0 && v.Command != row.CommandID {
		return SecretUse{}, roles.ErrConflict
	}
	return SecretUse{Tenant: c.TenantID, Book: c.BookID, Company: c.CompanyKey, Case: id, Subject: reg.SubjectKey, Command: row.CommandID, Scope: "entry/offer"}, nil
}

// issueCase 未分配标识从授权命令取得，已有的企业和账套不得移用。
func (v EntryRegistration) issueCase(c *ent.HcmCase) bool {
	return c.CompanyKey == v.Company && c.BusinessCode == "PER" &&
		(v.Tenant == 0 || int64(v.Tenant) == c.TenantID) && (v.Book == 0 || v.Book == c.BookID)
}
