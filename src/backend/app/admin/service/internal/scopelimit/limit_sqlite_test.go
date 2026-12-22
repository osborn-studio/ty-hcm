// 使用单连接 SQLite 在事务内复核授权修订和角色权限投影。
package scopelimit

import (
	"context"
	"database/sql"
	"go-wind-admin/app/admin/service/internal/cleanup"
	"slices"
	"testing"
	"time"

	"entgo.io/ent/dialect"
	entsql "entgo.io/ent/dialect/sql"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/enttest"
	"go-wind-admin/app/admin/service/internal/data/ent/rolepermission"
	"go-wind-admin/pkg/entgo/viewer"
	_ "modernc.org/sqlite"
)

// fixture 为每个用例创建新的内存库。
type fixture struct {
	t   *testing.T      // 本用例
	ctx context.Context // 已核管理事务的系统视图
	db  *ent.Client     // 独立存储
	in  Input           // 原始角色事项
}

// setup 创建一个可分配两家门店的角色上限输入。
func setup(t *testing.T) fixture {
	t.Helper()
	db, err := sql.Open("sqlite", "file::memory:?_pragma=foreign_keys(1)")
	if err != nil {
		t.Fatal(err)
	}
	db.SetMaxOpenConns(1)
	client := enttest.NewClient(t, enttest.WithOptions(ent.Driver(entsql.OpenDB(dialect.SQLite, db))))
	t.Cleanup(func() {
		if err := client.Close(); err != nil {
			t.Error(err)
		}
	})
	// 测试限定固定时刻，独立于运行时间。
	at := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	in := Input{TenantID: 1, BookID: 2, RoleID: 3, PermissionID: 4, MenuID: 5, Resource: "schedule", Action: "view",
		Reason: "核准门店管理", At: at, Until: at.AddDate(1, 0, 0), Objects: []Object{
			{Kind: "STORE", Key: "东店", Source: "v1"}, {Kind: "STORE", Key: "西店", Group: "甲", Source: "v1"}}}
	return fixture{t: t, ctx: viewer.NewSystemViewerContext(t.Context()), db: client, in: in}
}

// 0007-M 测试夹具说明：本项目生成的 Ent 客户端仅有 Tx，事务创建错误必须显式检查。
// apply 在独立事务中提交，随后回读持久化结果。
func (f fixture) apply(in Input) *ent.HcmGrant {
	f.t.Helper()
	tx, err := f.db.Tx(f.ctx)
	if err != nil {
		f.t.Fatal(err)
	}
	defer cleanup.Finish(tx.Rollback)
	id, err := Apply(f.ctx, tx, in)
	if err != nil {
		f.t.Fatal(err)
	}
	if err = tx.Commit(); err != nil {
		f.t.Fatal(err)
	}
	return f.db.HcmGrant.GetX(f.ctx, id)
}

// TestScopeCeiling 确认首个修订可回读，不自动扩大到任何成员。
func TestScopeCeiling(t *testing.T) {
	f := setup(t)
	g := f.apply(f.in)
	if g.RevisionNo != 1 || g.PermissionID != 4 || g.MenuID != 5 || g.Effect != "ALLOW" || !g.MenuEnabled {
		t.Fatal("首个授权未按指定事项建立")
	}
	objects, err := Decode(g)
	if err != nil || !slices.Equal(objects, f.in.Objects) {
		t.Fatal("范围对象不完整", err)
	}
	// 角色上限与个人授权分离。
	if f.db.HcmMemberScope.Query().ExistX(f.ctx) {
		t.Fatal("角色上限自动授予个人")
	}
	f.projection(rolepermission.StatusOn)
}

// projection 核对唯一的粗粒度投影，不得生成拒绝行。
func (f fixture) projection(status rolepermission.Status) {
	f.t.Helper()
	p := f.db.RolePermission.Query().OnlyX(f.ctx)
	if p.Status == nil || *p.Status != status || p.Effect == nil || *p.Effect != rolepermission.EffectAllow {
		f.t.Fatal("平台角色权限投影错误")
	}
}

// TestScopeRule 规则包含角色、资源及动作的完整边界，适配数据库长度。
func TestScopeRule(t *testing.T) {
	rule := Rule(2, "ab:c", "d")
	if len(rule) > 64 || len(rule) < 7 || rule[:6] != "scope:" || rule != Rule(2, "ab:c", "d") {
		t.Fatal("规则编号不稳定")
	}
	if rule == Rule(2, "ab", "c:d") || rule == Rule(3, "ab:c", "d") {
		t.Fatal("角色或事项混淆")
	}
}
