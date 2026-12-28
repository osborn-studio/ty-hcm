// 独立内存库核验业务事项在平台目录中的关联。
package scopeitem

import (
	"context"
	"database/sql"
	"errors"
	"testing"

	"entgo.io/ent/dialect"
	entsql "entgo.io/ent/dialect/sql"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/enttest"
	"go-wind-admin/app/admin/service/internal/roles"
	"go-wind-admin/pkg/entgo/viewer"
	_ "modernc.org/sqlite"
)

// fixture 在同一事务中检查业务目录，测试结束时放弃未提交的修改。
type fixture struct {
	ctx  context.Context // 测试系统上下文
	db   *ent.Client     // 隔离库
	tx   *ent.Tx         // 外层提供的写事务
	item Item            // 合成事项
}

// setup 提供无任何账号或授权的 SQLite 目录。
func setup(t *testing.T) fixture {
	t.Helper()
	raw, err := sql.Open("sqlite", "file::memory:?_pragma=foreign_keys(1)")
	success(t, err)
	raw.SetMaxOpenConns(1)
	db := enttest.NewClient(t, enttest.WithOptions(ent.Driver(entsql.OpenDB(dialect.SQLite, raw))))
	t.Cleanup(func() { success(t, db.Close()) })
	ctx := viewer.NewSystemViewerContext(t.Context())
	// 未主动结束的事务由清理函数回滚，避免同测试取消竞争。
	tx, err := db.Tx(context.WithoutCancel(ctx))
	success(t, err)
	// 已主动提交或回滚时无需再次处理。
	t.Cleanup(func() {
		if e := tx.Rollback(); !errors.Is(e, sql.ErrTxDone) {
			success(t, e)
		}
	})
	return fixture{ctx, db, tx, Item{"ROSTER", "VIEW", "排班查看"}}
}

// success 拒绝意外错误。
func success(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

// TestDirectoryTransaction 确认目录、菜单和关联一起创建，且不触碰管理员授权。
func TestDirectoryTransaction(t *testing.T) {
	f := setup(t)
	first, err := Ensure(f.ctx, f.tx, f.item)
	success(t, err)
	// 事项显示名变化不影响跨企业共享的稳定标识。
	f.item.Name = "另一企业显示名"
	second, err := Ensure(f.ctx, f.tx, f.item)
	success(t, err)
	if first != second || first.MenuID < 1 || first.PermissionID < 1 {
		t.Fatal("目录未幂等创建")
	}
	f.assertIndependent(t, first)
	// 外层取消应撤回新建的全部记录。
	success(t, f.tx.Rollback())
	if f.db.Permission.Query().CountX(f.ctx) != 0 || f.db.PermissionMenu.Query().CountX(f.ctx) != 0 || f.db.Menu.Query().CountX(f.ctx) != 0 {
		t.Fatal("回滚后仍有目录项")
	}
}

// assertIndependent 核对目录专用命名和真实关联。
func (f fixture) assertIndependent(t *testing.T, link Link) {
	t.Helper()
	p := f.tx.Permission.Query().OnlyX(f.ctx)
	m := f.tx.Menu.Query().OnlyX(f.ctx)
	r := f.tx.PermissionMenu.Query().OnlyX(f.ctx)
	// 独立权限点不得接管现有管理菜单。
	if *p.Code == "hcm:platform:manage" || *m.Name == "Hcm" || *m.Path == "/hcm" {
		t.Fatal("混入管理目录")
	}
	if int64(*r.PermissionID) != link.PermissionID || int64(*r.MenuID) != link.MenuID || *r.PermissionID != p.ID || *r.MenuID != m.ID {
		t.Fatal("未生成匹配的菜单关联")
	}
	// 该步骤不授予任何成员或角色。
	if f.tx.RolePermission.Query().CountX(f.ctx) != 0 {
		t.Fatal("直接分配了角色权限")
	}
}

// TestInvalidDirectory 拒绝接管平台目录、非法编码和缺少事务的请求。
func TestInvalidDirectory(t *testing.T) {
	f := setup(t)
	invalid := []string{"plat", "platform", "IAM", "admin", "Admin.roles", "PLAT-MANAGE", "iam_accounts", "x:y", " 人事", ""}
	// 先在内存检查所有非法资源。
	for _, resource := range invalid {
		_, err := Ensure(f.ctx, f.tx, Item{resource, "VIEW", "合成事项"})
		if !errors.Is(err, roles.ErrInvalid) {
			t.Fatalf("%q 未拦截", resource)
		}
	}
	// 动作不能作为分隔符，且必须显式传入事务。
	_, err := Ensure(f.ctx, f.tx, Item{"ROSTER", "a:b", "合成事项"})
	_, noTx := Ensure(f.ctx, nil, f.item)
	if !errors.Is(err, roles.ErrInvalid) || !errors.Is(noTx, roles.ErrInvalid) || f.tx.Permission.Query().CountX(f.ctx) != 0 {
		t.Fatal("非法请求未被拒绝或存在残留")
	}
}
