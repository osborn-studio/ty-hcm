// 管理端回读使用独立单连接 SQLite，不影响现有账号或授权。
package scopeview

import (
	"context"
	"database/sql"
	"errors"
	"testing"
	"time"

	"entgo.io/ent/dialect"
	entsql "entgo.io/ent/dialect/sql"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/enttest"
	"go-wind-admin/app/admin/service/internal/roles"
	"go-wind-admin/app/admin/service/internal/scopecatalog"
	"go-wind-admin/pkg/entgo/viewer"
	_ "modernc.org/sqlite"
)

// fixture 保留每个测试独立的目录、角色和数据库。
type fixture struct {
	t   *testing.T      // 当前用例
	ctx context.Context // 已经管理入口核验的系统视图
	db  *ent.Client     // 独立内存库
	q   Query           // 固定上下文
}

// setup 创建一条已启用的自定义角色，不默认配置业务权限。
func setup(t *testing.T) *fixture {
	t.Helper()
	db, err := sql.Open("sqlite", "file::memory:?_pragma=foreign_keys(1)")
	if err != nil {
		t.Fatal(err)
	}
	db.SetMaxOpenConns(1)
	c := enttest.NewClient(t, enttest.WithOptions(ent.Driver(entsql.OpenDB(dialect.SQLite, db))))
	t.Cleanup(func() {
		if err := c.Close(); err != nil {
			t.Error(err)
		}
	})
	// 本包在调用方验证账号及管理账套后开始读取。
	ctx := viewer.NewSystemViewerContext(t.Context())
	r := c.Role.Create().SetTenantID(1).SetType("TENANT").SetName("店长").SetCode("manager").SetStatus("ON").SaveX(ctx)
	c.HcmRoleProfile.Create().SetTenantID(1).SetID(int64(r.ID)).SetNameKey("店长").SetState("ENABLED").SetVersion(12).ExecX(ctx)
	q := Query{TenantID: 1, BookID: 2, RoleID: int64(r.ID), At: time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC), Catalog: catalog()}
	return &fixture{t: t, ctx: ctx, db: c, q: q}
}

// catalog 两个事项使用相同门店，但不能互相借用范围。
func catalog() scopecatalog.Catalog {
	stores := []scopecatalog.Object{
		{ID: "west", Kind: "STORE", Key: "s2", Name: "西店", Group: "pay"},
		{ID: "east", Kind: "STORE", Key: "s1", Name: "东店"},
	}
	return scopecatalog.Catalog{TenantID: 1, BookID: "2", Version: "v1", Items: []scopecatalog.Item{
		{ID: "view", Resource: "schedule", Action: "view", Name: "查看排班", Objects: stores},
		{ID: "approve", Resource: "schedule", Action: "approve", Name: "确认排班", Objects: stores},
	}}
}

// read 按指定成员读取，零表示只读角色配置。
func (f *fixture) read(member int64) View {
	f.t.Helper()
	q := f.q
	q.MemberID = member
	got, err := Load(f.ctx, f.db, q)
	if err != nil {
		f.t.Fatal(err)
	}
	return got
}

// reject 未授权或冲突均不可返回半成品。
func (f *fixture) reject(want error) {
	f.t.Helper()
	v, err := Load(f.ctx, f.db, f.q)
	if !errors.Is(err, want) || v.RoleName != "" || v.Assigned || len(v.Items) > 0 {
		f.t.Fatalf("预期 %v，实际 %v，或泄露了部分配置", want, err)
	}
}

// TestScopeViewEmpty 无上限也按目录顺序显示核准事项，无默认权限。
func TestScopeViewEmpty(t *testing.T) {
	f := setup(t)
	v := f.read(0)
	if v.RoleName != "店长" || v.RoleVersion != 12 || len(v.Items) != 2 || v.Items[0].ID != "view" || v.Items[1].ID != "approve" {
		t.Fatal("未返回本次角色版本或核准事项")
	}
	for _, item := range v.Items {
		if item.GrantID != 0 || item.Usable || len(item.Limit)+len(item.Selected) > 0 {
			t.Fatal("未配置却显示可用范围")
		}
	}
}

// TestScopeViewInvalid 不允许错配目录或使用平台管理员角色。
func TestScopeViewInvalid(t *testing.T) {
	f := setup(t)
	f.q.Catalog.TenantID++
	f.reject(roles.ErrInvalid)
	f.q.Catalog = catalog()
	f.q.Catalog.BookID = "3"
	f.reject(roles.ErrInvalid)
	// 账号管理能力不能通过业务分配获得。
	f.q.Catalog = catalog()
	f.db.Role.Update().SetCode("platform:admin").ExecX(f.ctx)
	f.reject(roles.ErrNotFound)
}

// TestScopeViewDisabled 业务状态和平台状态必须同时有效。
func TestScopeViewDisabled(t *testing.T) {
	f := setup(t)
	f.db.HcmRoleProfile.Update().SetState("DISABLED").ExecX(f.ctx)
	f.reject(roles.ErrNotFound)
	f.db.HcmRoleProfile.Update().SetState("ENABLED").ExecX(f.ctx)
	f.db.Role.Update().SetStatus("OFF").ExecX(f.ctx)
	f.reject(roles.ErrNotFound)
}
