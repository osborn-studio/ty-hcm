// 按已核准事项读取稳定关联，批量读取不能重建目录。
package scopeitem

import (
	"context"
	"errors"
	"testing"

	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/menu"
	"go-wind-admin/app/admin/service/internal/roles"
)

// TestActiveBatch 只回读已启用、完整的真实关联，查看与审批互不借用。
func TestActiveBatch(t *testing.T) {
	f := setup(t)
	extra := Item{"ROSTER", "APPROVE", "排班审批"}
	view, e := Ensure(f.ctx, f.tx, f.item)
	success(t, e)
	approve, e := Ensure(f.ctx, f.tx, extra)
	success(t, e)
	// 两个动作分别建立不同的权限与目录。
	if view.PermissionID == approve.PermissionID || view.MenuID == approve.MenuID {
		t.Fatal("查看和审批混用")
	}
	success(t, f.tx.Commit())
	f.assertBatch(t, extra, view, approve)
	// 单项失效后仍可读取另一有效事项。
	f.db.Menu.UpdateOneID(uint32(view.MenuID)).SetStatus(menu.StatusOff).ExecX(f.ctx)
	got, e := Active(f.ctx, f.db, []Item{f.item, extra})
	success(t, e)
	if len(got) != 1 || got[extra] != approve {
		t.Fatal("未按事项隔离停用目录")
	}
}

// assertBatch 验证所有读取使用固定批量查询，名称不同的同一动作仍能回读。
func (f fixture) assertBatch(t *testing.T, extra Item, view, approve Link) {
	t.Helper()
	count := 0
	f.db.Intercept(ent.InterceptFunc(func(next ent.Querier) ent.Querier {
		return ent.QuerierFunc(func(ctx context.Context, q ent.Query) (ent.Value, error) {
			count++
			return next.Query(ctx, q)
		})
	}))
	alias := Item{extra.Resource, extra.Action, "审批排班"}
	miss := Item{"ROSTER", "EDIT", "修改排班"}
	rows, e := Active(f.ctx, f.db, []Item{f.item, extra, miss, extra, alias, {"ADMIN", "VIEW", "平台管理"}})
	success(t, e)
	if len(rows) != 3 || rows[f.item] != view || rows[extra] != approve || rows[alias] != approve {
		t.Fatal("有效目录返回不完整")
	}
	// 缺失事项不能导致查询次数上升或目录写入。
	if count > 3 || f.db.Permission.Query().CountX(f.ctx) != 2 || f.db.Menu.Query().CountX(f.ctx) != 2 {
		t.Fatal("批量查询额外读写")
	}
}

// TestActiveMismatch 撤除、混用及歧义关联不作为当前可用条件。
func TestActiveMismatch(t *testing.T) {
	t.Run("关联移除", func(t *testing.T) { missing(t, func(f fixture) { f.tx.PermissionMenu.Delete().ExecX(f.ctx) }) })
	t.Run("关联混用", func(t *testing.T) { missing(t, foreignMenu) })
	t.Run("同名菜单", func(t *testing.T) { missing(t, ambiguousMenu) })
}

// missing 确认关联已损坏时只读检查不会写入。
func missing(t *testing.T, alter func(fixture)) {
	t.Helper()
	f := setup(t)
	_, err := Ensure(f.ctx, f.tx, f.item)
	success(t, err)
	alter(f)
	before := f.tx.PermissionMenu.Query().CountX(f.ctx)
	rows, err := Active(f.ctx, f.tx.Client(), []Item{f.item})
	success(t, err)
	if len(rows) != 0 || f.tx.PermissionMenu.Query().CountX(f.ctx) != before {
		t.Fatal("继续使用失效关联或擅自修复")
	}
}

// TestActiveErrors 空输入不授予数据，存储故障不能当作无权限返回。
func TestActiveErrors(t *testing.T) {
	f := setup(t)
	rows, err := Active(f.ctx, f.tx.Client(), nil)
	success(t, err)
	if len(rows) > 0 {
		t.Fatal("空输入返回数据")
	}
	_, err = Active(f.ctx, nil, []Item{f.item})
	if !errors.Is(err, roles.ErrInvalid) {
		t.Fatal("缺少数据库依赖未报错")
	}
	ctx, cancel := context.WithCancel(f.ctx)
	cancel()
	_, err = Active(ctx, f.tx.Client(), []Item{f.item})
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("依赖故障被吞掉 %v", err)
	}
}
