// 当前分配必须与适用的目录项、同一角色及同一修订匹配。
package scopeproof

import "testing"

// TestProjection 拆开任何平台投影均不能继续回读。
func TestProjection(t *testing.T) {
	for name, change := range map[string]func(*fixture){
		"菜单关闭":   func(f *fixture) { f.db.Menu.Update().SetStatus("OFF").ExecX(f.ctx) },
		"权限关闭":   func(f *fixture) { f.db.Permission.Update().SetStatus("OFF").ExecX(f.ctx) },
		"菜单关联删除": func(f *fixture) { f.db.PermissionMenu.Delete().ExecX(f.ctx) },
		"角色关联关闭": func(f *fixture) { f.db.RolePermission.Update().SetStatus("OFF").ExecX(f.ctx) },
		"角色授权停用": func(f *fixture) { f.db.HcmGrant.Update().SetMenuEnabled(false).ExecX(f.ctx) },
		// 即使目录完好，错误的企业授权也不能放行。
		"上限被撤销":  func(f *fixture) { f.db.HcmGrant.Update().SetRevokedAt(f.key.At).ExecX(f.ctx) },
		"错误规则":   func(f *fixture) { f.db.HcmGrant.Update().SetRuleKey("hcm:platform:manage").ExecX(f.ctx) },
		"成员撤销":   func(f *fixture) { f.db.HcmMemberScope.Update().SetRevokedAt(f.key.At).ExecX(f.ctx) },
		"核准目录缺失": func(f *fixture) { f.t.Setenv("PLAT_SCOPE_CATALOG_FILE", "") },
		"其他账套":   func(f *fixture) { f.db.HcmMemberScope.Update().SetBookID(f.book + 1).ExecX(f.ctx) },
	} {
		t.Run(name, func(t *testing.T) { f := withScope(t); change(f); f.expect(0) })
	}
}

// withScope 返回具备单条有效范围的隔离样本。
func withScope(t *testing.T) *fixture {
	t.Helper()
	f := setup(t)
	f.catalog("v1")
	g := f.grant(f.role)
	f.put(f.assignment, g, f.role).SetScopeKind("STORE").SetScopeKey("st1").SetGroupKey("w1").ExecX(f.ctx)
	f.expect(1)
	return f
}

// TestTwoRoles 相同事项由不同角色独立授权。撤销一项后不抹去另一项。
func TestTwoRoles(t *testing.T) {
	f := withScope(t)
	rid := f.newRole("副店长")
	a := f.newAssignment(f.book, rid)
	g := f.grant(rid)
	// 该角色的授权不能与原角色的分配拼接。
	f.put(f.assignment, g, f.role).SetScopeKind("STORE").SetScopeKey("st2").SetGroupKey("w2").ExecX(f.ctx)
	f.expect(1)
	f.put(a, g, rid).SetScopeKind("STORE").SetScopeKey("st2").SetGroupKey("w2").ExecX(f.ctx)
	f.expect(2)
	// 停用原角色后保留副店长自己的授权。
	f.db.HcmRoleProfile.UpdateOneID(int64(f.role)).SetState("DISABLED").ExecX(f.ctx)
	row := f.expect(1)[0]
	if row.ObjectID != "west" || row.RoleID != int64(rid) {
		t.Fatal("角色或门店错位", row)
	}
}
