// 成员分配写入测试使用独立 SQLite 内存库和合成标识。
package memberwrite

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
	"go-wind-admin/app/admin/service/internal/data/ent/hcmassignment"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmmemberscope"
	"go-wind-admin/app/admin/service/internal/data/ent/membershiprole"
	"go-wind-admin/pkg/entgo/viewer"
	_ "modernc.org/sqlite"
)

// fixture 保存一次成员写入验收的隔离存储和统一时刻。
type fixture struct {
	db    *ent.Client     // 内存库客户端
	ctx   context.Context // 系统查看上下文
	at    time.Time       // 本次办理时刻
	until time.Time       // 默认分配截止时刻
}

// newFixture 建立不依赖外部服务和真实数据的独立内存库。
func newFixture(t *testing.T) *fixture {
	t.Helper()
	sqlDB, err := sql.Open("sqlite", "file::memory:?_pragma=foreign_keys(1)")
	expectError(t, err, nil)
	sqlDB.SetMaxOpenConns(1)
	client := enttest.NewClient(t, enttest.WithOptions(ent.Driver(entsql.OpenDB(dialect.SQLite, sqlDB))))
	t.Cleanup(func() { expectError(t, client.Close(), nil) })
	at := time.Date(2026, 12, 17, 8, 0, 0, 0, time.UTC)
	return &fixture{db: client, ctx: viewer.NewSystemViewerContext(t.Context()), at: at, until: at.Add(24 * time.Hour)}
}

// validInput 返回一份已经外层验权的合成成员分配。
func (f *fixture) validInput() Input {
	day := time.Date(2026, 12, 17, 0, 0, 0, 0, time.UTC)
	return Input{TenantID: 10, BookID: 11, RoleID: 30, MembershipID: 20, BindingID: 40, ActorID: 50,
		At: f.at, From: f.at.Add(-time.Hour), Until: f.until, Reason: "门店职责调整",
		Scopes: []Scope{{GrantID: 60, Kind: "STORE", Key: "store-1", Source: "catalog-v1", DateFrom: day, DateTo: day},
			{GrantID: 61, Kind: "STORE", Key: "store-2", Group: "payroll-a", Source: "catalog-v1", DateFrom: day, DateTo: day}}}
}

// apply 在外层事务中调用被测写入口，成功后由测试助手提交。
func (f *fixture) apply(t *testing.T, in Input) (int64, error) {
	t.Helper()
	tx, err := f.db.Tx(f.ctx)
	expectError(t, err, nil)
	id, err := Apply(f.ctx, tx, in)
	// 失败时由外层回滚，成功时由外层提交。
	if err != nil {
		_ = tx.Rollback()
		return id, err
	}
	expectError(t, tx.Commit(), nil)
	return id, nil
}

// expectError 使用 errors.Is 保留业务错误分类断言。
func expectError(t *testing.T, err, want error) {
	t.Helper()
	if !errors.Is(err, want) {
		t.Fatalf("得到错误 %v，预期 %v", err, want)
	}
}

// TestApplyCreatesAssignmentScopesAndProjection 核对新分配、批量范围和平台投影的完整字段。
func TestApplyCreatesAssignmentScopesAndProjection(t *testing.T) {
	f := newFixture(t)
	in := f.validInput()
	id, err := f.apply(t, in)
	expectError(t, err, nil)
	if id < 1 {
		t.Fatalf("新分配标识无效：%d", id)
	}
	f.assertAssignment(t, id, in)
	f.assertScopes(t, id, in)
	f.assertProjection(t, in, membershiprole.StatusActive)
}

// assertAssignment 核对分配的主体、人员绑定、办理依据和有效期。
func (f *fixture) assertAssignment(t *testing.T, id int64, in Input) {
	t.Helper()
	row := f.db.HcmAssignment.Query().Where(hcmassignment.ID(id)).OnlyX(f.ctx)
	if row.TenantID != in.TenantID || row.BookID != in.BookID || row.MembershipID != in.MembershipID || row.RoleID != in.RoleID ||
		row.BindingID == nil || *row.BindingID != in.BindingID || row.AssignedBy != in.ActorID || row.Reason != in.Reason ||
		!row.ValidFrom.Equal(in.From) || !row.ValidUntil.Equal(in.Until) || row.RevokedAt != nil {
		t.Fatalf("分配字段错误：%+v", row)
	}
}

// assertScopes 核对范围跟随分配有效期，空工资组约束保存为 NULL。
func (f *fixture) assertScopes(t *testing.T, id int64, in Input) {
	t.Helper()
	rows := f.db.HcmMemberScope.Query().Where(hcmmemberscope.AssignmentID(id)).Order(ent.Asc(hcmmemberscope.FieldGrantID)).AllX(f.ctx)
	if len(rows) != len(in.Scopes) {
		t.Fatalf("范围数量错误：%d", len(rows))
	}
	// 逐条核对已经批量写入的范围，不在循环中访问数据库。
	for i, row := range rows {
		want := in.Scopes[i]
		if row.GrantID != want.GrantID || row.RoleID != in.RoleID || row.ScopeKind != want.Kind || row.ScopeKey != want.Key ||
			row.SourceVersion != want.Source || !row.DateFrom.Equal(want.DateFrom) || !row.DateTo.Equal(want.DateTo) ||
			!row.ValidFrom.Equal(in.From) || !row.ValidUntil.Equal(in.Until) {
			t.Fatalf("第 %d 条范围错误：%+v", i, row)
		}
	}
	if rows[0].GroupKey != nil || rows[1].GroupKey == nil || *rows[1].GroupKey != "payroll-a" {
		t.Fatalf("工资组空值映射错误：%+v", rows)
	}
}

// assertProjection 核对唯一平台成员角色关联的状态和起止时刻。
func (f *fixture) assertProjection(t *testing.T, in Input, status membershiprole.Status) {
	t.Helper()
	row := f.db.MembershipRole.Query().Where(membershiprole.TenantID(uint32(in.TenantID)),
		membershiprole.MembershipID(uint32(in.MembershipID)), membershiprole.RoleID(uint32(in.RoleID))).OnlyX(f.ctx)
	if row.Status != status || row.StartAt == nil || !row.StartAt.Equal(in.From) || row.EndAt == nil || !row.EndAt.Equal(in.Until) ||
		row.AssignedAt == nil || !row.AssignedAt.Equal(in.At) || row.AssignedBy == nil || *row.AssignedBy != uint32(in.ActorID) {
		t.Fatalf("平台投影错误：%+v", row)
	}
}
