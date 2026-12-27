// 启用原件与双方权限的冻结依据，核对时从原成员重查。
package directory

import (
	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/app/admin/service/internal/perstore"
	"go-wind-admin/app/admin/service/internal/roles"
	"go-wind-admin/app/admin/service/internal/scopeproof"
)

// freezeOpening 同一原件与依据才允许采用。核对人另按本次权限检查。
func (x *openingSession) freezeOpening(t perstore.ImportTemplateRef) error {
	maker, err := x.openingMaker()
	if err != nil {
		return err
	}
	f := &x.frozen
	f.Maker = maker.Basis
	f.Facts = orgDigest([]any{x.unit, t, x.rule.Enable.ID, x.rule.Rule.PolicyID, x.post.ID, x.duty.Duty.ID, x.duty.Payroll.ID, f.Maker, f.Binding, f.Attempt})
	// 每家公司原号必须先查历史水位。
	q := data.OpeningNumbers{Tenant: x.lookup.Tenant, Person: f.Subject, Original: map[string]string{t.Company: x.row.Values["原工号"]}}
	raised, err := data.CheckOpeningNumbers(x.ctx, x.Tx, q)
	if err != nil {
		return err
	}
	if len(raised) != 0 {
		return roles.ErrConflict
	}
	return nil
}

// openingMaker 再核原账号代次、实际成员和同一授权来源。
func (x *openingSession) openingMaker() (per.ActionAuthority, error) {
	r, f := x.access, x.frozen
	if f.Binding != x.binding {
		k := scopeproof.Key{BookID: x.lookup.Book, TenantID: x.Actor.TenantID, UserID: f.User, MembershipID: f.Member, Epoch: f.Epoch, At: x.Now}
		proof, err := scopeproof.Inspect(x.ctx, x.Tx.Client(), k, r.cat)
		if err != nil {
			return per.ActionAuthority{}, err
		}
		r.proof, r.q.Actor, r.q.Member = proof, f.Actor, int64(f.Member)
	}
	return x.openingAuthority(r, "enroll_submit")
}

// openingAuthority 来源摘要只覆盖当前获权的一项，不能混用其他岗位或别店字段。
func (x *openingSession) openingAuthority(r personnelRead, action string) (per.ActionAuthority, error) {
	items := personnelItems(r.cat)
	for _, row := range r.proof.Rows {
		it, ok := items[row.ItemID]
		if !ok || it.Action != action || row.Kind != "STORE" || row.ObjectID != x.object || row.Key != x.store {
			continue
		}
		if r.proof.Denied(r.cat, it.ID, x.object) || !personnelAllowed(r.q, it, row) {
			continue
		}
		area := per.ActionArea{Book: x.lookup.Book, Company: x.row.Values["公司"], Store: x.store}
		basis := orgDigest([]any{r.cat.Version, r.q.Member, r.q.Actor, row.DirectID, row.AssignmentID, row.GrantID, row.ItemID, area})
		return per.ActionAuthority{Tenant: x.lookup.Tenant, Root: r.q.Actor, Action: action, Areas: []per.ActionArea{area}, Basis: basis, Salary: true}, nil
	}
	return per.ActionAuthority{}, roles.ErrForbidden
}
