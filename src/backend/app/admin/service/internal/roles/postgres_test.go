// 通过独立 PostgreSQL 模式验证事务、并发写及重放。
package roles

import (
	"crypto/rand"
	"go-wind-admin/app/admin/service/internal/scopetest"
	"os"
	"testing"

	"go-wind-admin/app/admin/service/internal/localdb"
)

// postgresStore 仅为当前测试申请隔离模式，严禁使用开发库。
func postgresStore(t *testing.T) (*Store, Actor) {
	t.Helper()
	raw := os.Getenv("PLAT_TEST_DSN")
	// 未配置专用测试库时显式报告跳过。
	if raw == "" {
		t.Skip("未配置本地测试库")
	}
	ctx := t.Context()
	db, err := localdb.OpenTest(ctx, raw)
	expect(t, err, nil)
	t.Cleanup(db.Close)
	expect(t, db.Prepare(ctx), nil)
	// 仅在隔离模式建立首个管理成员。
	account, err := db.Account(ctx, "operator", rand.Text())
	expect(t, err, nil)
	s := New(db.Client)
	expect(t, s.EnsurePresets(ctx, account.TenantID), nil)
	expect(t, db.BindAdmin(ctx, account), nil)
	book := scopetest.Grant(t, db.Client, scopetest.Principal{Tenant: account.TenantID, User: account.UserID, Member: account.MembershipID})
	return s, Actor{BookID: book, TenantID: account.TenantID, UserID: account.UserID, MembershipID: account.MembershipID, Admin: true, Epoch: 1}
}

// prepared 为两次并发变更取同一版本的预览。
func prepared(t *testing.T, s *Store, a Actor, c Change) Change {
	t.Helper()
	p, err := s.Preview(t.Context(), a, c)
	expect(t, err, nil)
	c.GuardVersion = p.GuardVersion
	return c
}

// raceRoles 从相同快照提交两次变更，只允许一份生效。
func raceRoles(t *testing.T, s *Store, a Actor, requests [2]Change) Row {
	t.Helper()
	results := make(chan error, 2)
	// 并发提交同一快照生成的两份操作。
	for _, c := range requests {
		go func() { _, err := s.Change(t.Context(), a, c); results <- err }()
	}
	first, second := <-results, <-results
	// 写入顺序不确定，先分离成功和冲突。
	if first != nil {
		first, second = second, first
	}
	expect(t, first, nil)
	expect(t, second, ErrConflict)
	rows, n, err := s.List(t.Context(), a, Filter{Query: "店长"})
	expect(t, err, nil)
	// 唯一约束下只能有一条生效记录。
	if n != 1 || len(rows) != 1 {
		t.Fatalf("并发后读回 %d 条", n)
	}
	return rows[0]
}

// TestRolePostgres 保证名称、角色版本及幂等处理都由数据库事务保护。
func TestRolePostgres(t *testing.T) {
	s, a := postgresStore(t)
	x := prepared(t, s, a, createInput("店长 A"))
	y := prepared(t, s, a, createInput("店长a"))
	r := raceRoles(t, s, a, [2]Change{x, y})
	// 确认新角色从首版开始。
	if r.Version != 1 {
		t.Fatal("创建版本错误")
	}
	raceEdits(t, s, a, r)
}

// raceEdits 同一角色按相同版本修改，失败的一方不能覆盖胜者。
func raceEdits(t *testing.T, s *Store, a Actor, r Row) {
	edit := nextAction(r, "EDIT")
	edit.Description = "改职责"
	edit = prepared(t, s, a, edit)
	enable := prepared(t, s, a, nextAction(r, "ENABLE"))
	r = raceRoles(t, s, a, [2]Change{edit, enable})
	// 两个修改只能增加一次版本。
	if r.Version != 2 {
		t.Fatal("更新版本错误")
	}
	// 以实际被采纳的请求作为重试键。
	if r.State == "ENABLED" {
		edit = enable
	}
	replay, err := New(s.client).Change(t.Context(), a, edit)
	expect(t, err, nil)
	// 重试不得产生第三条成功事件。
	if replay != r || s.client.HcmEvent.Query().CountX(t.Context()) != 2 {
		t.Fatal("重放多写或版本错误")
	}
}
