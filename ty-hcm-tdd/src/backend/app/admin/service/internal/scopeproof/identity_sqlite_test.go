// 以独立 SQLite 模式验证读者身份与当前分配。
package scopeproof

import (
	"context"
	"database/sql"
	"testing"
	"time"

	"entgo.io/ent/dialect"
	entsql "entgo.io/ent/dialect/sql"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/enttest"
	"go-wind-admin/pkg/entgo/viewer"
	_ "modernc.org/sqlite"
)

// fixture 的账号、成员及人员键全部为合成值。
type fixture struct {
	t          *testing.T      // 本用例
	ctx        context.Context // 本次隔离环境
	db         *ent.Client     // 单连接 SQLite
	key        Key             // 登录后身份
	bind       int64           // 当前关联
	book       int64           // 账套
	role       uint32          // 当前角色
	assignment int64           // 分配
}

// setup 为每个测试单独建库。
func setup(t *testing.T) *fixture {
	t.Helper()
	db, err := sql.Open("sqlite", "file::memory:?_pragma=foreign_keys(1)")
	if err != nil {
		t.Fatal(err)
	}
	db.SetMaxOpenConns(1)
	// 单连接保证事务访问同一个内存库。
	client := enttest.NewClient(t, enttest.WithOptions(ent.Driver(entsql.OpenDB(dialect.SQLite, db))))
	t.Cleanup(func() {
		if err := client.Close(); err != nil {
			t.Error(err)
		}
	})
	f := &fixture{t: t, ctx: viewer.NewSystemViewerContext(t.Context()), db: client}
	f.identity()
	f.assign()
	return f
}

// identity 使用上海当地日期与 UTC 不同的时间点。
func (f *fixture) identity() {
	db, ctx := f.db, f.ctx
	at := time.Date(2026, 2, 1, 17, 0, 0, 0, time.UTC)
	tid := db.Tenant.Create().SetCode("a").SetName("甲").SetStatus("ON").SaveX(ctx).ID
	uid := db.User.Create().SetTenantID(tid).SetUsername("test").SetRealname("合成人员").SetStatus("NORMAL").SaveX(ctx).ID
	mid := db.Membership.Create().SetTenantID(tid).SetUserID(uid).SetIsPrimary(true).SaveX(ctx).ID
	db.HcmAccountEpoch.Create().SetID(int64(uid)).ExecX(ctx)
	f.key = Key{TenantID: tid, UserID: uid, MembershipID: mid, Epoch: 1, At: at}
	f.bind = db.HcmPersonBinding.Create().SetUserID(int64(uid)).SetBoundAt(at).
		SetPersonKey("p1").SetEvidenceRef("v1").SaveX(ctx).ID
}

// assign 一条有真实上下文的当前分配。
func (f *fixture) assign() {
	db, ctx, k := f.db, f.ctx, f.key
	f.book = db.HcmBook.Create().SetTenantID(int64(k.TenantID)).SetStatus("ENABLED").
		SetCode("B").SetName("甲账套").SetTimeZone("Asia/Shanghai").SaveX(ctx).ID
	f.role = f.newRole("店长")
	f.assignment = f.newAssignment(f.book, f.role)
}

// newRole 建立有效企业角色及平台关系。
func (f *fixture) newRole(name string) uint32 {
	db, ctx, k := f.db, f.ctx, f.key
	rid := db.Role.Create().SetTenantID(k.TenantID).SetName(name).SetCode(name).SetType("TENANT").SetStatus("ON").SaveX(ctx).ID
	db.HcmRoleProfile.Create().SetTenantID(int64(k.TenantID)).SetID(int64(rid)).SetState("ENABLED").SetNameKey(name).ExecX(ctx)
	db.MembershipRole.Create().SetTenantID(k.TenantID).SetMembershipID(k.MembershipID).
		SetRoleID(rid).SetStatus("ACTIVE").ExecX(ctx)
	return rid
}

// newAssignment 从核验时间开始至七日后到期。
func (f *fixture) newAssignment(book int64, rid uint32) int64 {
	k := f.key
	return f.db.HcmAssignment.Create().SetTenantID(int64(k.TenantID)).SetBookID(book).
		SetMembershipID(int64(k.MembershipID)).SetRoleID(int64(rid)).SetBindingID(f.bind).SetAssignedBy(1).
		SetValidFrom(k.At).SetValidUntil(k.At.AddDate(0, 0, 7)).SetReason("测试").SaveX(f.ctx).ID
}

// TestIdentity 先验证单一有效账套，再撤销旧身份。
func TestIdentity(t *testing.T) {
	f := setup(t)
	s, err := subject(f.ctx, f.db, f.key)
	if err != nil || s == nil || s.book.ID != f.book || s.assignments[f.assignment] == nil {
		t.Fatal("未取得当前账套的分配", err)
	}
	// 原会话版本应立即失效。
	f.db.HcmAccountEpoch.Update().AddVersion(1).ExecX(f.ctx)
	f.empty()
}

// empty 不得返回未满足核准条件的分配。
func (f *fixture) empty() {
	f.t.Helper()
	s, err := subject(f.ctx, f.db, f.key)
	if err != nil || s != nil {
		f.t.Fatal("存在无效分配", err)
	}
}

// TestBooks 两个有效账套需要显式选择，不得任取。
func TestBooks(t *testing.T) {
	f := setup(t)
	next := f.db.HcmBook.Create().SetTenantID(int64(f.key.TenantID)).SetCode("C").
		SetName("乙账套").SetTimeZone("Asia/Shanghai").SetStatus("ENABLED").SaveX(f.ctx)
	f.newAssignment(next.ID, f.role)
	f.empty()
}
