// 角色仓储测试使用独立内存数据库和平台真实模型。
package roles

import (
	"crypto/rand"
	"database/sql"
	"errors"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmroleprofile"
	"go-wind-admin/app/admin/service/internal/scopetest"
	"go-wind-admin/pkg/entgo/viewer"
	"testing"

	"entgo.io/ent/dialect"
	entsql "entgo.io/ent/dialect/sql"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/enttest"
	_ "modernc.org/sqlite"
)

// expect 核验错误类型。
func expect(t *testing.T, err, want error) {
	t.Helper()
	// 逐项比对预期业务错误。
	if !errors.Is(err, want) {
		t.Fatalf("得到 %v，预期 %v", err, want)
	}
}

// newTestStore 单连接内存库，避免不同连接得到不同数据。
func newTestStore(t *testing.T) *Store {
	db, err := sql.Open("sqlite", "file::memory:?_pragma=foreign_keys(1)")
	expect(t, err, nil)
	db.SetMaxOpenConns(1)
	opt := enttest.WithOptions(ent.Driver(entsql.OpenDB(dialect.SQLite, db)))
	client := enttest.NewClient(t, opt)
	t.Cleanup(func() { expect(t, client.Close(), nil) })
	return New(client)
}

// makeActor 为两个互不关联的企业建立独立成员。
func makeActor(t *testing.T, s *Store) Actor {
	ctx := viewer.NewSystemViewerContext(t.Context())
	tenant := s.client.Tenant.Create().SetCode(rand.Text()).SetName(rand.Text()).SetStatus("ON").SaveX(ctx)
	user := s.client.User.Create().SetTenantID(tenant.ID).SetUsername(rand.Text()).SetStatus("NORMAL").SaveX(ctx)
	member := s.client.Membership.Create().SetTenantID(tenant.ID).SetUserID(user.ID).SetIsPrimary(true).SetStatus("ACTIVE").SaveX(ctx)
	s.client.HcmAccountEpoch.Create().SetID(int64(user.ID)).SaveX(ctx)
	expect(t, s.EnsurePresets(ctx, tenant.ID), nil)
	a := Actor{TenantID: tenant.ID, UserID: user.ID, MembershipID: member.ID, Admin: true, Epoch: 1}
	grantAdmin(t, s, a)
	a.BookID = scopetest.Grant(t, s.client, scopetest.Principal{Tenant: a.TenantID, User: a.UserID, Member: a.MembershipID})
	return a
}

// TestRolePresets 幂等建立四个预设，跨企业角色不能混入列表。
func TestRolePresets(t *testing.T) {
	ctx := viewer.NewSystemViewerContext(t.Context())
	s := newTestStore(t)
	a := makeActor(t, s)
	b := makeActor(t, s)
	expect(t, s.EnsurePresets(ctx, a.TenantID), nil)
	rows, n, err := s.List(ctx, a, Filter{Page: 1, PageSize: 2})
	expect(t, err, nil)
	// 同时检查当前页、总数及初始化版本。
	if len(rows) != 2 || n != 4 || rows[0].Kind != "PRESET" || rows[0].Version != 1 {
		t.Fatalf("预设错误 %v %d", rows, n)
	}
	rows, n, err = s.List(ctx, a, Filter{Query: "HR"})
	expect(t, err, nil)
	// 预设可按名称检索。
	if len(rows) != 1 || n != 1 || rows[0].Code != "hcm:hr" {
		t.Fatalf("HR 预设缺失 %v", rows)
	}
	a.MembershipID = b.MembershipID
	_, _, err = s.List(ctx, a, Filter{})
	expect(t, err, ErrForbidden)
}

// TestRoleAdminRecheck 同一请求即使预览成功也必须重验管理员资格。
func TestRoleAdminRecheck(t *testing.T) {
	s := newTestStore(t)
	a := makeActor(t, s)
	c := prepared(t, s, a, createInput("店长"))
	// 预览通过后模拟管理员扩展状态失效。
	rows, _, err := s.List(t.Context(), a, Filter{Query: "系统管理员"})
	expect(t, err, nil)
	err = s.client.HcmRoleProfile.Update().Where(hcmroleprofile.ID(int64(rows[0].ID))).SetState("DISABLED").Exec(t.Context())
	expect(t, err, nil)
	_, err = s.Change(t.Context(), a, c)
	expect(t, err, ErrForbidden)
	_, _, err = s.List(t.Context(), a, Filter{})
	expect(t, err, ErrForbidden)
}
