// 独立 PostgreSQL 模式验证并发切换、原会话撤销和真实授权锁。
package identity

import (
	"go-wind-admin/app/admin/service/internal/localdb"
	"go-wind-admin/app/admin/service/internal/scopetest"
	"os"
	"testing"
)

// bookPostgres 只允许专用测试库的随机模式。
func bookPostgres(t *testing.T) fixture {
	t.Helper()
	dsn := os.Getenv("PLAT_TEST_DSN")
	if dsn == "" {
		t.Skip("未配置隔离 PostgreSQL 库")
	}
	db, err := localdb.OpenTest(t.Context(), dsn)
	if err != nil {
		t.Fatal("无法打开独立 PostgreSQL 模式")
	}
	// 只在此模式内创建账户和两个管理账套。
	t.Cleanup(db.Close)
	expect(t, db.Prepare(t.Context()), nil)
	f := postgresAccount(t, db)
	f.manager.EnableBookSelection()
	return f
}

// TestBookConcurrent 同一令牌并发选择只能提交一次，另一会话仍持有原账套。
func TestBookConcurrent(t *testing.T) {
	f := bookPostgres(t)
	first := f.login(t)
	a := f.bookActor(t, first)
	other := scopetest.Grant(t, f.db, scopetest.Principal{Tenant: a.TenantID, User: a.UserID, Member: a.MembershipID})
	second := f.login(t)
	result := make(chan error, 2)
	for _, id := range []int64{a.BookID, other} {
		go func() { _, err := f.manager.SelectBook(f.ctx, second.Access, id); result <- err }()
	}
	// 仅当前登录轮换，较早的独立会话保持可用。
	oneSwitch(t, result)
	f.dead(t, second)
	if f.bookActor(t, first).BookID != a.BookID {
		t.Fatal("并发切换误改独立登录")
	}
}

// oneSwitch 并发的两次提交仅有一次成功。
func oneSwitch(t *testing.T, result <-chan error) {
	t.Helper()
	left, right := <-result, <-result
	if left != nil {
		left, right = right, left
	}
	expect(t, left, nil)
	expect(t, right, ErrUnauthenticated)
}

// TestBookGuard 不能在企业授权锁记录丢失时签发新的选账上下文。
func TestBookGuard(t *testing.T) {
	f := bookPostgres(t)
	first := f.login(t)
	a := f.bookActor(t, first)
	f.db.HcmTenantGuard.Delete().ExecX(f.ctx)
	_, err := f.manager.SelectBook(f.ctx, first.Access, a.BookID)
	expect(t, err, ErrBookUnavailable)
}
