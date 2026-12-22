// 业务模板整批创建目录时核对平台关联。
package scopeitem

import (
	"errors"
	"testing"

	"go-wind-admin/app/admin/service/internal/data/ent/menu"
	"go-wind-admin/app/admin/service/internal/roles"
)

// TestTemplateDirectory 共享动作只创建一次，预览不写入。
func TestTemplateDirectory(t *testing.T) {
	f := setup(t)
	original, err := Ensure(f.ctx, f.tx, f.item)
	success(t, err)
	alias := Item{"ROSTER", "VIEW", "另一账套的展示名"}
	extra := Item{"ROSTER", "EDIT", "编辑"}
	items := []Item{extra, alias, f.item, extra}
	// 预览区分空目录与不可用目录。
	preview, err := Candidates(f.ctx, f.tx.Client(), items)
	success(t, err)
	if len(preview) != 3 || preview[alias] != original || preview[extra] != (Link{}) || f.tx.Menu.Query().CountX(f.ctx) != 1 {
		t.Fatal("预览未保留已核准动作或提前建了目录")
	}
	// 创建和幂等重用不串用菜单。
	links, err := EnsureBatch(f.ctx, f.tx, items)
	success(t, err)
	f.checkTemplate(t, items, links)
}

// checkTemplate 重读结果并核验权限、菜单和关联的数量。
func (f fixture) checkTemplate(t *testing.T, items []Item, links map[Item]Link) {
	t.Helper()
	again, err := EnsureBatch(f.ctx, f.tx, items)
	success(t, err)
	if len(links) != 3 || links[items[0]].PermissionID == 0 || links[items[0]].MenuID == links[f.item].MenuID ||
		links[items[1]] != links[f.item] || again[items[0]] != links[items[0]] {
		t.Fatal("批量创建重复、串用或丢失事项")
	}
	// 一对一稳定关联。
	if f.tx.Menu.Query().CountX(f.ctx) != 2 || f.tx.Permission.Query().CountX(f.ctx) != 2 || f.tx.PermissionMenu.Query().CountX(f.ctx) != 2 {
		t.Fatal("目录未幂等写入")
	}
}

// TestTemplateInactive 停用目录不能从角色管理恢复。
func TestTemplateInactive(t *testing.T) {
	f := setup(t)
	l, err := Ensure(f.ctx, f.tx, f.item)
	success(t, err)
	f.tx.Menu.UpdateOneID(uint32(l.MenuID)).SetStatus(menu.StatusOff).ExecX(f.ctx)
	items := []Item{f.item, {"ROSTER", "EDIT", "编辑"}}
	preview, err := Candidates(f.ctx, f.tx.Client(), items)
	success(t, err)
	// 无效项不能作为新目录处理。
	if _, ok := preview[f.item]; ok {
		t.Fatal("停用目录被重新开放")
	}
	if _, err = EnsureBatch(f.ctx, f.tx, items); !errors.Is(err, roles.ErrConflict) || f.tx.Menu.Query().CountX(f.ctx) != 1 {
		t.Fatal("冲突未在写入前拦截", err)
	}
}
