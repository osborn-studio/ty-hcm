// 核准后的写入沿用原有授权写入器，范围和期限只取自原申请。
package allocation

import (
	"go-wind-admin/app/admin/service/internal/data/ent"
	d "go-wind-admin/app/admin/service/internal/data/ent/hcmdirectgrant"
	"go-wind-admin/app/admin/service/internal/directgrant"
	"go-wind-admin/app/admin/service/internal/grantbasis"
	"go-wind-admin/app/admin/service/internal/roles"
)

// installHold 返回新授权的身份，来源依据由核准步骤补齐。
func (x *operation) installHold(h grantbasis.HoldDetail) (grantbasis.Grant, error) {
	g := grantbasis.Grant{Tenant: int64(x.actor.TenantID), Book: x.actor.BookID, Kind: h.Kind,
		Binding: x.target.BindingID, At: x.now, Person: x.target.PersonKey}
	var err error
	// 两类申请只能各自还原，内容缺失时不猜测。
	switch {
	case h.Kind == grantbasis.Assignment && h.Scope != nil:
		h.Scope.From = x.upcoming(h.Scope.From)
		g.From = h.Scope.From
		g.Row, err = x.installScope(h)
	case h.Kind == grantbasis.Direct && h.Direct != nil:
		h.Direct.From = x.upcoming(h.Direct.From)
		g.From = h.Direct.From
		g.Row, err = x.installDirect(h)
	default:
		err = roles.ErrConflict
	}
	return g, err
}

// installScope 角色版本、目录、上限、原分配或人员任何一项变化都要重新申请。
func (x *operation) installScope(h grantbasis.HoldDetail) (int64, error) {
	// 企业版本会因其他办理推进，由事实摘要代替。
	h.Scope.GuardVersion = x.guard
	if err := x.inspect(h.Scope); err != nil {
		return 0, err
	}
	if x.holdFacts(h.Scope.RoleId) != h.Facts {
		return 0, roles.ErrConflict
	}
	return x.persist(h.Scope)
}

// installDirect 与授权面板使用同一目录、组织和现有记录核算。
func (x *operation) installDirect(h grantbasis.HoldDetail) (int64, error) {
	t := x.target
	rows, err := x.tx.HcmDirectGrant.Query().Where(d.TenantID(int64(x.actor.TenantID)), d.BookID(x.actor.BookID), d.UserID(int64(t.ID)),
		d.BindingID(t.BindingID), d.MembershipID(int64(t.MembershipID))).Order(ent.Desc(d.FieldID)).All(x.ctx)
	if err != nil {
		return 0, err
	}
	in := directgrant.Context{Actor: x.actor, Target: int64(t.ID), Membership: int64(t.MembershipID), Binding: t.BindingID,
		Now: x.now, Zone: x.zone.String(), Catalog: x.catalog, Orgs: x.organizations, Records: rows, Approved: true}
	_, facts, err := in.Hold(h.Direct)
	if err != nil {
		return 0, err
	}
	// 事项条件、对象、期限或人员有变化时不能按旧申请授予。
	if facts != h.Facts {
		return 0, roles.ErrConflict
	}
	_, receipt, err := in.Change(x.ctx, x.tx, h.Direct)
	return receipt.GetId(), err
}
