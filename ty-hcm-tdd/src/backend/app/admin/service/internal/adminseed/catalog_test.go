// 目录复用与冲突：同标识目录严格核实后原样复用；标识不符、已停用、已删除或关联相悖时拒绝接管。
package adminseed

import (
	"testing"
	"time"

	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/menu"
	"go-wind-admin/app/admin/service/internal/data/ent/permission"
	"go-wind-admin/app/admin/service/internal/data/ent/rolepermission"
)

// TestAdminSeedReusesCatalog 已存在同标识且启用的权限码和 Hcm 菜单时原样复用，只补齐缺少的关联。
func TestAdminSeedReusesCatalog(t *testing.T) {
	f := newFixture(t)
	ctx := sysContext(t)
	p := existingPermission(t, f)
	m := newMenu(f, "Hcm", "/hcm", menu.StatusOn).SetType(menu.TypeMenu).SaveX(ctx)
	in := f.input()
	id, err := f.seed(t, in, true)
	expect(t, err, nil)
	s := f.load(t, id)
	// 授权引用既有目录，目录及关联在全库保持唯一。
	if int64(p.ID) != s.grant.PermissionID || int64(m.ID) != s.grant.MenuID ||
		catalogCount(t, f)["permission"] != 1 || catalogCount(t, f)["menu"] != 1 {
		t.Fatalf("未复用既有目录 %+v", s.grant)
	}
	// 既有菜单的路径和类型不被改写。
	if again := f.client.Menu.GetX(ctx, m.ID); *again.Path != "/hcm" || *again.Type != menu.TypeMenu {
		t.Fatalf("改写了既有菜单 %+v", again)
	}
	checkCatalog(t, f, in, s.grant)
}

// TestAdminSeedSharesCatalogAcrossTenants 第二个企业初始化时复用全局目录，角色权限关联按企业各自建立。
func TestAdminSeedSharesCatalogAcrossTenants(t *testing.T) {
	f := newFixture(t)
	other := prepare(t, f.client)
	_, err := f.seed(t, f.input(), true)
	expect(t, err, nil)
	second := other.input()
	id, err := other.seed(t, second, true)
	expect(t, err, nil)
	// 权限码、菜单和菜单关联全库唯一，角色权限关联每个企业一条。
	if got := catalogCount(t, f); got["permission"] != 1 || got["menu"] != 1 || got["link"] != 1 || got["rolePerm"] != 2 {
		t.Fatalf("目录未按全局复用 %v", got)
	}
	checkCatalog(t, f, second, f.load(t, id).grant)
}

// TestAdminSeedRejectsCatalogConflict 目录同标识但属性不符、已停用、已删除或角色关联相悖时拒绝，不接管。
func TestAdminSeedRejectsCatalogConflict(t *testing.T) {
	for name, alter := range conflictCases() {
		t.Run(name, func(t *testing.T) {
			f := newFixture(t)
			alter(t, f)
			before := f.residue(t)
			_, err := f.seed(t, f.input(), true)
			expect(t, err, ErrConflict)
			// 冲突时不得新增任何行，也不得推进配置版本。
			expectUnchanged(t, f, before)
			expectGuard(t, f, 1)
		})
	}
}

// TestAdminSeedKeepsDisabledCatalog 目录已停用或已删除时保持原状，不借初始化重新启用或恢复。
func TestAdminSeedKeepsDisabledCatalog(t *testing.T) {
	f := newFixture(t)
	ctx := sysContext(t)
	p := platformPermission(f, "停用", permission.StatusOff).SaveX(ctx)
	m := newMenu(f, "Hcm", "/hcm", menu.StatusOn).SaveX(ctx)
	_, err := f.seed(t, f.input(), true)
	expect(t, err, ErrConflict)
	// 停用的权限仍停用。
	if isOn(f.client.Permission.GetX(ctx, p.ID).Status) {
		t.Fatal("停用的权限被重新启用")
	}
	f.client.Menu.UpdateOneID(m.ID).SetStatus(menu.StatusOff).SetDeletedAt(time.Now()).ExecX(ctx)
	_, err = f.seed(t, f.input(), true)
	expect(t, err, ErrConflict)
	// 已删除的菜单不得被恢复，也不得再建一条同名同路径菜单。
	if again := f.client.Menu.GetX(ctx, m.ID); again.DeletedAt == nil || isOn(again.Status) {
		t.Fatalf("菜单状态被改写 %+v", again)
	}
	if n := f.client.Menu.Query().Where(menu.Name("Hcm")).CountX(ctx); n != 1 {
		t.Fatalf("菜单数 %d，预期 1", n)
	}
}

// TestAdminSeedReportsConstraintAsConflict 已删除的权限菜单关联仍占用唯一键时按冲突返回，不泄露数据库错误。
func TestAdminSeedReportsConstraintAsConflict(t *testing.T) {
	f := newFixture(t)
	ctx := sysContext(t)
	p := existingPermission(t, f)
	m := newMenu(f, "Hcm", "/hcm", menu.StatusOn).SaveX(ctx)
	// 软删除的关联仍占用唯一键。
	link := f.client.PermissionMenu.Create().SetPermissionID(p.ID).SetMenuID(m.ID).SaveX(ctx)
	f.client.PermissionMenu.UpdateOneID(link.ID).SetDeletedAt(time.Now()).ExecX(ctx)
	before := f.residue(t)
	_, err := f.seed(t, f.input(), true)
	expect(t, err, ErrConflict)
	// 不恢复已删除的关联，也不留下其他写入。
	expectUnchanged(t, f, before)
	expectGuard(t, f, 1)
}

// existingPermission 直接写入一条启用的平台管理权限码，模拟其他企业已建立的目录。
func existingPermission(t *testing.T, f *fixture) *ent.Permission {
	t.Helper()
	return platformPermission(f, "既有名称", permission.StatusOn).SaveX(sysContext(t))
}

// catalogCount 只取平台目录相关各表的行数。
func catalogCount(t *testing.T, f *fixture) map[string]int {
	t.Helper()
	r := f.residue(t)
	return map[string]int{"permission": r["permission"], "menu": r["menu"], "link": r["link"], "rolePerm": r["rolePerm"]}
}

// expectUnchanged 断言初始化被拒绝后各表行数与前置数据完全一致。
func expectUnchanged(t *testing.T, f *fixture, before map[string]int) {
	t.Helper()
	// 逐表比较，前置没有的表也必须为零。
	for name, n := range f.residue(t) {
		// 任意新增都说明冲突时仍有写入。
		if n != before[name] {
			t.Fatalf("%s 行数 %d，前置 %d", name, n, before[name])
		}
	}
}

// conflictCases 合并与平台目录标识相同但不可复用的前置数据。
func conflictCases() map[string]func(*testing.T, *fixture) {
	cases := menuConflictCases()
	// 追加权限码和角色权限关联的场景。
	for name, alter := range permissionConflictCases() {
		cases[name] = alter
	}
	return cases
}

// menuConflictCases Hcm 菜单同名或同路径，但不可复用。
func menuConflictCases() map[string]func(*testing.T, *fixture) {
	return map[string]func(*testing.T, *fixture){
		// 名称相同但路径不同。
		"Hcm 菜单路径不同": func(t *testing.T, f *fixture) {
			newMenu(f, "Hcm", "/other", menu.StatusOn).SaveX(sysContext(t))
		},
		// 路径已被其他名称占用。
		"/hcm 已被其他名称占用": func(t *testing.T, f *fixture) {
			newMenu(f, "Other", "/hcm", menu.StatusOn).SaveX(sysContext(t))
		},
		// 同名同路径菜单已停用。
		"Hcm 菜单已停用": func(t *testing.T, f *fixture) {
			newMenu(f, "Hcm", "/hcm", menu.StatusOff).SaveX(sysContext(t))
		},
		// 同名同路径菜单在不同父节点下有多条。
		"Hcm 菜单有多条": func(t *testing.T, f *fixture) { duplicatedMenus(t, f) },
	}
}

// permissionConflictCases 权限码或本企业角色权限关联同标识，但不可复用。
func permissionConflictCases() map[string]func(*testing.T, *fixture) {
	return map[string]func(*testing.T, *fixture){
		// 权限码已停用。
		"权限码已停用": func(t *testing.T, f *fixture) {
			platformPermission(f, "停用", permission.StatusOff).SaveX(sysContext(t))
		},
		// 权限码已软删除。
		"权限码已删除": func(t *testing.T, f *fixture) {
			platformPermission(f, "已删除", permission.StatusOn).SetDeletedAt(time.Now()).SaveX(sysContext(t))
		},
		// 角色已对该权限建立拒绝关联。
		"角色权限已关联为拒绝": func(t *testing.T, f *fixture) {
			p := existingPermission(t, f)
			rolePermission(f, p).SetEffect(rolepermission.EffectDeny).SetStatus(rolepermission.StatusOn).ExecX(sysContext(t))
		},
		// 角色与权限的允许关联已停用。
		"角色权限关联已停用": func(t *testing.T, f *fixture) {
			p := existingPermission(t, f)
			rolePermission(f, p).SetEffect(rolepermission.EffectAllow).SetStatus(rolepermission.StatusOff).ExecX(sysContext(t))
		},
	}
}

// newMenu 返回一条菜单的构造器，名称、路径和状态由用例指定。
func newMenu(f *fixture, name, path string, status menu.Status) *ent.MenuCreate {
	return f.client.Menu.Create().SetName(name).SetPath(path).SetStatus(status)
}

// platformPermission 返回平台管理权限码的构造器，名称和状态由用例指定。
func platformPermission(f *fixture, name string, status permission.Status) *ent.PermissionCreate {
	return f.client.Permission.Create().SetName(name).SetCode("hcm:platform:manage").SetStatus(status)
}

// rolePermission 返回本企业管理员角色与指定权限的关联构造器。
func rolePermission(f *fixture, p *ent.Permission) *ent.RolePermissionCreate {
	return f.client.RolePermission.Create().SetTenantID(f.tenant.ID).SetRoleID(f.role.ID).SetPermissionID(p.ID)
}

// duplicatedMenus 同名同路径的 Hcm 菜单在不同父节点下出现两条，无法确定应复用哪一条。
func duplicatedMenus(t *testing.T, f *fixture) {
	t.Helper()
	ctx := sysContext(t)
	parent := f.client.Menu.Create().SetName("根").SetPath("/root").SetStatus(menu.StatusOn).SaveX(ctx)
	// 根节点和子节点各一条，数据库的同父唯一键允许两者并存。
	newMenu(f, "Hcm", "/hcm", menu.StatusOn).SaveX(ctx)
	newMenu(f, "Hcm", "/hcm", menu.StatusOn).SetParentID(parent.ID).SaveX(ctx)
}
