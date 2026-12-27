// 接收或补齐委托时，从实际主成员和审批节点核实委托双方，不能只看一方持权。
package allocation

import (
	"encoding/json"

	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/roles"
	"go-wind-admin/app/admin/service/internal/scopeproof"
)

// verifyDelegation 用统一决策查询预约时点的两方身份和业务资格。
func (x *operation) verifyDelegation(row *ent.HcmDelegation) error {
	a, at := x.actor, x.now
	if row.ValidFrom.After(at) {
		at = row.ValidFrom
	}
	team, err := scopeproof.TeamAt(x.ctx, x.tx.Client(), scopeproof.Key{TenantID: a.TenantID, BookID: a.BookID, UserID: a.UserID,
		MembershipID: a.MembershipID, Epoch: a.Epoch, At: at})
	if err != nil {
		return err
	}
	p, d := team.Members[uint32(row.PrincipalMemberID)], team.Members[uint32(row.DelegateMemberID)]
	if p == nil || d == nil || p.BindingID != row.PrincipalBindingID || d.BindingID != row.DelegateBindingID {
		return roles.ErrForbidden
	}
	// 新办、补件都不可借同人另一身份，或跨节点、跨对象的批准。
	if err = x.distinct(p.Person, d.Person); err != nil {
		return err
	}
	return checkDelegatedScope(row, team, p, d)
}

// checkDelegatedScope 受托范围的每个对象都要有该节点的独立完整来源。
func checkDelegatedScope(row *ent.HcmDelegation, team scopeproof.Team, p, d *scopeproof.Colleague) error {
	var keys []string
	if json.Unmarshal(row.ScopeSpec, &keys) != nil || len(keys) == 0 {
		return roles.ErrInvalid
	}
	nodes := map[string]bool{}
	for _, item := range team.Catalog.Items {
		if item.Profile != nil && item.Profile.Node == row.NodeCode && (row.BusinessCode != "PER" || item.Resource == "personnel") {
			nodes[item.ID] = true
		}
	}
	// 给定受托人通过并不代表委托人也通过。
	if !covers(p, keys, nodes) || !covers(d, keys, nodes) {
		return roles.ErrForbidden
	}
	return nil
}

// covers 仅匹配核准的目录对象，不按姓名或组织近似映射。
func covers(m *scopeproof.Colleague, keys []string, nodes map[string]bool) bool {
	allowed := map[string]bool{}
	for _, v := range m.Rows {
		if nodes[v.ItemID] {
			allowed[v.ObjectID] = true
		}
	}
	for _, key := range keys {
		if !allowed[key] {
			return false
		}
	}
	return true
}
