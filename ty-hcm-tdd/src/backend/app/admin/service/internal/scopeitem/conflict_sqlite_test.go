// 验证停用及撤销的目录不会因保存成员上限被重新接管。
package scopeitem

import (
	"errors"
	"testing"
	"time"

	"go-wind-admin/app/admin/service/internal/data/ent/menu"
	"go-wind-admin/app/admin/service/internal/data/ent/permission"
	"go-wind-admin/app/admin/service/internal/roles"
)

// TestDirectoryConflict 各类异常均不能自动修复，也不能继续办理。
func TestDirectoryConflict(t *testing.T) {
	// 先验证权限点，再验证菜单和映射。
	checkPermissionConflicts(t)
	checkMenuConflicts(t)
	checkLinkConflicts(t)
}

// checkPermissionConflicts 不借用停用或软删除的权限点。
func checkPermissionConflicts(t *testing.T) {
	t.Run("停用权限", func(t *testing.T) {
		checkConflict(t, func(f fixture) { f.tx.Permission.Update().SetStatus(permission.StatusOff).ExecX(f.ctx) })
	})
	t.Run("删除权限", func(t *testing.T) {
		checkConflict(t, func(f fixture) { f.tx.Permission.Update().SetDeletedAt(time.Now()).ExecX(f.ctx) })
	})
}

// checkMenuConflicts 不借用停用、软删除、改名或歧义菜单。
func checkMenuConflicts(t *testing.T) {
	t.Run("停用菜单", func(t *testing.T) {
		checkConflict(t, func(f fixture) { f.tx.Menu.Update().SetStatus(menu.StatusOff).ExecX(f.ctx) })
	})
	t.Run("删除菜单", func(t *testing.T) {
		checkConflict(t, func(f fixture) { f.tx.Menu.Update().SetDeletedAt(time.Now()).ExecX(f.ctx) })
	})
	t.Run("路径被改", func(t *testing.T) {
		checkConflict(t, func(f fixture) { f.tx.Menu.Update().SetPath("/hcm").ExecX(f.ctx) })
	})
	t.Run("菜单已改名", func(t *testing.T) {
		checkConflict(t, func(f fixture) { f.tx.Menu.Update().SetName("Hcm").ExecX(f.ctx) })
	})
	t.Run("同名菜单", func(t *testing.T) { checkConflict(t, ambiguousMenu) })
}

// checkLinkConflicts 不允许重新启用删除的关联或继续使用关联到其他目录的权限点。
func checkLinkConflicts(t *testing.T) {
	t.Run("已删除关联", func(t *testing.T) {
		checkConflict(t, func(f fixture) { f.tx.PermissionMenu.Update().SetDeletedAt(time.Now()).ExecX(f.ctx) })
	})
	t.Run("菜单混用", func(t *testing.T) { checkConflict(t, foreignMenu) })
}

// checkConflict 复用同一核验流程，每个场景独立建库。
func checkConflict(t *testing.T, alter func(fixture)) {
	t.Helper()
	f := setup(t)
	_, err := Ensure(f.ctx, f.tx, f.item)
	success(t, err)
	alter(f)
	// 即使有权配置成员也无权改变已有目录的启停状态。
	_, err = Ensure(f.ctx, f.tx, f.item)
	if !errors.Is(err, roles.ErrConflict) {
		t.Fatalf("应拒绝复用，实际为 %v", err)
	}
}

// ambiguousMenu 在另一父级下复制同名菜单。
func ambiguousMenu(f fixture) {
	a := f.tx.Menu.Query().OnlyX(f.ctx)
	f.tx.Menu.Create().SetParentID(a.ID).SetName(*a.Name).SetPath("/hcm").SetType(menu.TypeCatalog).SetStatus(menu.StatusOn).ExecX(f.ctx)
}

// foreignMenu 将已有权限码额外关联到平台菜单。
func foreignMenu(f fixture) {
	p := f.tx.Permission.Query().OnlyIDX(f.ctx)
	other := f.tx.Menu.Create().SetName("Hcm").SetPath("/hcm").SetType(menu.TypeCatalog).SetStatus(menu.StatusOn).SaveX(f.ctx)
	f.tx.PermissionMenu.Create().SetPermissionID(p).SetMenuID(other.ID).ExecX(f.ctx)
}
