// 企业账号目录测试使用隔离内存库和合成账号。
package accountdirectory

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"testing"
	"time"

	"entgo.io/ent/dialect"
	entsql "entgo.io/ent/dialect/sql"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/enttest"
	"go-wind-admin/app/admin/service/internal/data/ent/membership"
	"go-wind-admin/app/admin/service/internal/data/ent/user"
	"go-wind-admin/pkg/entgo/viewer"
	_ "modernc.org/sqlite"
)

// fixture 保存一次目录验收的独立存储和统一快照。
type fixture struct {
	db     *ent.Client     // 内存库客户端
	sqlDB  *sql.DB         // 隔离库控制连接
	ctx    context.Context // 系统查看上下文
	at     time.Time       // 统一核验时刻
	tenant *ent.Tenant     // 当前企业
	book   *ent.HcmBook    // 当前账套
}

// accountSpec 描述合成账号及其成员有效区间。
type accountSpec struct {
	username string     // 登录名
	realname string     // 姓名
	userID   uint32     // 指定账号主键
	memberID uint32     // 指定成员主键
	status   string     // 账号状态
	member   string     // 成员状态
	start    *time.Time // 成员生效时刻
	end      *time.Time // 成员结束时刻
	epoch    bool       // 是否建立账号版本
}

// account 保存合成账号的稳定标识。
type account struct {
	user   *ent.User            // 平台账号
	member *ent.Membership      // 企业成员
	epoch  *ent.HcmAccountEpoch // 账号失效版本
}

// bookInput 聚合隔离库账套夹具参数。
type bookInput struct {
	db       *ent.Client     // 内存库客户端
	ctx      context.Context // 系统查看上下文
	tenantID uint32          // 企业标识
	status   string          // 账套状态
}

// newFixture 建立只含一个启用账套的独立企业。
func newFixture(t *testing.T) *fixture {
	t.Helper()
	db, err := sql.Open("sqlite", "file::memory:?_pragma=foreign_keys(1)")
	expectError(t, err, nil)
	db.SetMaxOpenConns(1)
	client := enttest.NewClient(t, enttest.WithOptions(ent.Driver(entsql.OpenDB(dialect.SQLite, db))))
	t.Cleanup(func() { expectError(t, client.Close(), nil) })
	ctx := viewer.NewSystemViewerContext(t.Context())
	tenant := client.Tenant.Create().SetCode("tenant-a").SetName("甲企业").SetStatus("ON").SaveX(ctx)
	book := addBook(t, bookInput{db: client, ctx: ctx, tenantID: tenant.ID, status: "ENABLED"})
	return &fixture{db: client, sqlDB: db, ctx: ctx, at: time.Date(2026, 12, 17, 8, 0, 0, 0, time.UTC), tenant: tenant, book: book}
}

// addBook 为指定企业增加合成账套。
func addBook(t *testing.T, in bookInput) *ent.HcmBook {
	t.Helper()
	return in.db.HcmBook.Create().SetTenantID(int64(in.tenantID)).SetCode(fmt.Sprintf("book-%d-%s", in.tenantID, in.status)).
		SetName("合成账套").SetTimeZone("Asia/Shanghai").SetStatus(in.status).SaveX(in.ctx)
}

// addAccount 按合成参数创建账号、成员及可选身份版本。
func (f *fixture) addAccount(t *testing.T, in accountSpec) account {
	t.Helper()
	if in.status == "" {
		in.status = "NORMAL"
	}
	if in.member == "" {
		in.member = "ACTIVE"
	}
	uCreate := f.db.User.Create().SetTenantID(f.tenant.ID).SetUsername(in.username).SetRealname(in.realname).SetStatus(user.Status(in.status))
	if in.userID > 0 {
		uCreate.SetID(in.userID)
	}
	u := uCreate.SaveX(f.ctx)
	m := f.testMember(u, in)
	a := account{user: u, member: m}
	if in.epoch {
		a.epoch = f.db.HcmAccountEpoch.Create().SetID(int64(u.ID)).SaveX(f.ctx)
	}
	return a
}

// scope 返回当前企业与账套的目录范围。
func (f *fixture) scope() Scope {
	return Scope{TenantID: f.tenant.ID, BookID: f.book.ID, At: f.at}
}

// expectError 使用 errors.Is 核对业务错误分类。
func expectError(t *testing.T, err, want error) {
	t.Helper()
	if !errors.Is(err, want) {
		t.Fatalf("得到错误 %v，预期 %v", err, want)
	}
}

// TestListPagingAndText 核对过滤后总数、稳定分页和两种文本匹配。
func TestListPagingAndText(t *testing.T) {
	f := newFixture(t)
	first := f.addAccount(t, accountSpec{username: "alice", realname: "林一", epoch: true})
	second := f.addAccount(t, accountSpec{username: "bob", realname: "张三", epoch: true})
	f.addAccount(t, accountSpec{username: "carol", realname: "王五", status: "DISABLED", epoch: true})
	rows, total, err := List(f.ctx, f.db, f.scope(), Filter{PageSize: 2})
	expectError(t, err, nil)
	if total != 3 || len(rows) != 2 || rows[0].ID != first.user.ID || rows[1].ID != second.user.ID {
		t.Fatalf("首页或总数错误：%+v，total=%d", rows, total)
	}
	rows, total, err = List(f.ctx, f.db, f.scope(), Filter{Page: 2, PageSize: 2})
	expectError(t, err, nil)
	if total != 3 || len(rows) != 1 || rows[0].Status != "DISABLED" {
		t.Fatalf("次页或停用状态错误：%+v，total=%d", rows, total)
	}
	assertTextFilters(t, f, first, second)
}

// assertTextFilters 分别核验登录名和真实姓名的包含匹配。
func assertTextFilters(t *testing.T, f *fixture, first, second account) {
	t.Helper()
	rows, total, err := List(f.ctx, f.db, f.scope(), Filter{Query: "lic"})
	expectError(t, err, nil)
	if total != 1 || len(rows) != 1 || rows[0].ID != first.user.ID {
		t.Fatalf("登录名过滤错误：%+v，total=%d", rows, total)
	}
	rows, total, err = List(f.ctx, f.db, f.scope(), Filter{Query: "张三"})
	expectError(t, err, nil)
	if total != 1 || len(rows) != 1 || rows[0].ID != second.user.ID {
		t.Fatalf("姓名过滤错误：%+v，total=%d", rows, total)
	}
}

// TestOneBasicDetail 详情只返回目录字段和当前成员版本。
func TestOneBasicDetail(t *testing.T) {
	f := newFixture(t)
	start := f.at.Add(-time.Hour)
	end := f.at.Add(24 * time.Hour)
	a := f.addAccount(t, accountSpec{username: "detail", realname: "详情", start: &start, end: &end, epoch: true})
	row, err := One(f.ctx, f.db, f.scope(), a.user.ID)
	expectError(t, err, nil)
	if row.ID != a.user.ID || row.MembershipID != a.member.ID || row.Epoch != 1 || row.Username != "detail" ||
		row.Realname != "详情" || row.StartAt == nil || !row.StartAt.Equal(start) || row.EndAt == nil || !row.EndAt.Equal(end) {
		t.Fatalf("详情字段错误：%+v", row)
	}
	_, err = One(f.ctx, f.db, f.scope(), a.user.ID+100)
	expectError(t, err, ErrNotFound)
}

// testMember 使用独立的成员编号验证两类主键不能混用。
func (f *fixture) testMember(u *ent.User, in accountSpec) *ent.Membership {
	mCreate := f.db.Membership.Create().SetTenantID(f.tenant.ID).SetUserID(u.ID).SetStatus(membership.Status(in.member)).
		SetNillableStartAt(in.start).SetNillableEndAt(in.end)
	if in.memberID > 0 {
		mCreate.SetID(in.memberID)
	}
	return mCreate.SaveX(f.ctx)
}
