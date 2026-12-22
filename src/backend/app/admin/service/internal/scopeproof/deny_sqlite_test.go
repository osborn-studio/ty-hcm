// 显式拒绝不要求额外的成员范围，也不应随菜单关闭而失效。
package scopeproof

import (
	"testing"

	"go-wind-admin/app/admin/service/internal/data/ent"
)

// deny 东店工资组遇到拒绝，西店保持不变。
func (f *fixture) deny(rid uint32) *ent.HcmGrant {
	g := f.db.HcmGrant.Query().OnlyX(f.ctx)
	return f.db.HcmGrant.Create().SetTenantID(g.TenantID).SetBookID(g.BookID).SetRoleID(int64(rid)).
		SetResourceCode(g.ResourceCode).SetActionCode(g.ActionCode).SetMenuID(g.MenuID).SetPermissionID(g.PermissionID).
		SetRuleKey("deny-east").SetEffect("DENY").SetMenuEnabled(false).SetFieldPolicy(g.FieldPolicy).SetStateSet(g.StateSet).
		SetValidFrom(g.ValidFrom).SetValidUntil(g.ValidUntil).SetReason("合成拒绝").
		SetCeiling([]byte(`[{"kind":"STORE","key":"st1","group":"w1","source":"v1"}]`)).SaveX(f.ctx)
}

// TestDeny 不同角色的一条明确拒绝覆盖其他角色的同事项允许，且不能影响未命中范围。
func TestDeny(t *testing.T) {
	f := withScope(t)
	g := f.db.HcmGrant.Query().OnlyIDX(f.ctx)
	f.put(f.assignment, g, f.role).SetScopeKind("STORE").SetScopeKey("st2").SetGroupKey("w2").ExecX(f.ctx)
	other := f.newRole("代理店长")
	d := f.deny(other)
	// 未获得该角色分配时拒绝不适用。
	f.expect(2)
	f.newAssignment(f.book, other)
	if row := f.expect(1)[0]; row.ObjectID != "west" {
		t.Fatal("显式拒绝影响了其他门店", row)
	}
	// 拒绝到期后仅恢复一直存在的允许。
	f.db.HcmGrant.UpdateOne(d).SetRevokedAt(f.key.At).ExecX(f.ctx)
	f.expect(2)
}
