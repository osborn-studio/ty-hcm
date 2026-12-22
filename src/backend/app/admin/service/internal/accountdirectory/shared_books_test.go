// 企业账号身份清理使用受控的跨账套影响预览。
package accountdirectory

import (
	"os"
	"testing"
	"time"

	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/localdb"
	"go-wind-admin/pkg/entgo/viewer"
)

// sharedPostgres 只在专用测试库的独立模式验证跨账套归属。
func sharedPostgres(t *testing.T) *fixture {
	t.Helper()
	raw := os.Getenv("PLAT_TEST_DSN")
	// 测试库缺失时不接触开发库。
	if raw == "" {
		t.Skip("未配置本地测试库")
	}
	ctx := viewer.NewSystemViewerContext(t.Context())
	db, err := localdb.OpenTest(ctx, raw)
	expectError(t, err, nil)
	t.Cleanup(db.Close)
	expectError(t, db.Prepare(ctx), nil)
	tenant := db.Client.Tenant.Create().SetCode("shared").SetName("合成企业").SetStatus("ON").SaveX(ctx)
	book := addBook(t, bookInput{db: db.Client, ctx: ctx, tenantID: tenant.ID, status: "ENABLED"})
	return &fixture{db: db.Client, ctx: ctx, tenant: tenant, book: book, at: time.Now().UTC().Truncate(time.Second)}
}

// sharedData 在本账套和另一受管账套分别建立当前、预约和已结束的关联。
func sharedData(t *testing.T, f *fixture, other *ent.HcmBook) impactData {
	t.Helper()
	a := f.addAccount(t, accountSpec{username: "shared-a", userID: 10, memberID: 20, epoch: true})
	b := f.addAccount(t, accountSpec{username: "shared-b", userID: 11, memberID: 21, epoch: true})
	r := f.addRole(t, "Shared", "ON", "ENABLED")
	from, until, next := f.at.Add(-time.Hour), f.at.Add(3*time.Hour), f.at.Add(time.Hour)
	ab := f.addBinding(t, bindingInput{account: a, person: "bound-a", bound: from})
	bb := f.addBinding(t, bindingInput{account: b, person: "bound-b", bound: from})
	f.addAssignment(t, assignmentInput{account: a, book: f.book, role: r, from: from, until: until})
	f.addAssignment(t, assignmentInput{account: a, book: other, role: r, from: next, until: until})
	f.addAssignment(t, assignmentInput{account: a, book: other, role: r, from: from, until: f.at})
	f.addDelegation(t, delegationInput{key: "now", book: f.book, principal: a, delegate: b, from: from, until: until}, ab, bb)
	f.addDelegation(t, delegationInput{key: "later", book: other, principal: b, delegate: a, from: next, until: until}, bb, ab)
	f.addDelegation(t, delegationInput{key: "cancel", book: other, principal: b, delegate: a, from: next, until: until, revoked: &f.at}, bb, ab)
	return impactData{a: a, b: b, role: r, principal: ab, delegate: bb}
}

// TestSharedOnePostgres 共享资格仅扩大指定账号的影响统计，保留单账列表和旧详情的隔离。
func TestSharedOnePostgres(t *testing.T) {
	f := sharedPostgres(t)
	other := f.addAdditionalBook(t, "shared-other", "ENABLED")
	records := sharedData(t, f, other)
	_, err := One(f.ctx, f.db, f.scope(), records.a.user.ID)
	expectError(t, err, ErrNotFound)
	scope := f.scope()
	scope.Shared = true
	rows, total, err := List(f.ctx, f.db, scope, Filter{})
	expectError(t, err, nil)
	assertAccountIDs(t, rows, total)
	first, err := One(f.ctx, f.db, scope, records.a.user.ID)
	expectError(t, err, nil)
	second, err := One(f.ctx, f.db, scope, records.b.user.ID)
	expectError(t, err, nil)
	if first.Assignments != 2 || second.Assignments != 0 || first.Delegations != 2 || second.Delegations != 2 {
		t.Fatalf("跨账套清理影响数错误 %+v %+v", first, second)
	}
	assertDisabledBookHidden(t, f, other, records)
}

// assertDisabledBookHidden 停用账套中的存续预约必须同时保护委托双方，结束后恢复可见。
func assertDisabledBookHidden(t *testing.T, f *fixture, other *ent.HcmBook, records impactData) {
	t.Helper()
	scope := f.scope()
	scope.Shared = true
	f.db.HcmBook.UpdateOne(other).SetStatus("DISABLED").ExecX(f.ctx)
	_, err := One(f.ctx, f.db, scope, records.a.user.ID)
	expectError(t, err, ErrNotFound)
	_, err = One(f.ctx, f.db, scope, records.b.user.ID)
	expectError(t, err, ErrNotFound)
	scope.At = f.at.Add(3 * time.Hour)
	row, err := One(f.ctx, f.db, scope, records.a.user.ID)
	expectError(t, err, nil)
	if row.Assignments != 0 || row.Delegations != 0 {
		t.Fatal("过期分配或委托仍计入影响")
	}
}

// TestSharedOneOtherBook 单独在另一受管账套分配的成员也可预览身份清理。
func TestSharedOneOtherBook(t *testing.T) {
	f := newFixture(t)
	other := f.addAdditionalBook(t, "other-only", "ENABLED")
	a := f.addAccount(t, accountSpec{username: "other-only", epoch: true})
	r := f.addRole(t, "Outside", "ON", "ENABLED")
	f.addAssignment(t, assignmentInput{account: a, book: other, role: r, from: f.at, until: f.at.Add(time.Hour)})
	scope := f.scope()
	scope.Shared = true
	row, err := One(f.ctx, f.db, scope, a.user.ID)
	expectError(t, err, nil)
	if row.Assignments != 1 || len(row.Roles) != 0 {
		t.Fatal("跨账套影响遗漏或泄露异账套角色")
	}
}

// TestSharedOneCrossEnterprise 异企成员、异企及损坏的账套关联均不得进入共享预览。
func TestSharedOneCrossEnterprise(t *testing.T) {
	f := newFixture(t)
	other := f.db.Tenant.Create().SetCode("outside").SetName("乙企业").SetStatus("ON").SaveX(f.ctx)
	book := addBook(t, bookInput{db: f.db, ctx: f.ctx, tenantID: other.ID, status: "ENABLED"})
	scope := f.scope()
	scope.Shared = true
	a := f.addAccount(t, accountSpec{username: "mixed", epoch: true})
	f.db.Membership.Create().SetTenantID(other.ID).SetUserID(a.user.ID).SetStatus("ACTIVE").SaveX(f.ctx)
	_, err := One(f.ctx, f.db, scope, a.user.ID)
	expectError(t, err, ErrNotFound)
	b := f.addAccount(t, accountSpec{username: "foreign-link", epoch: true})
	r := f.addRole(t, "Damage", "ON", "ENABLED")
	f.addAssignment(t, assignmentInput{account: b, book: book, role: r, from: f.at, until: f.at.Add(time.Hour)})
	_, err = One(f.ctx, f.db, scope, b.user.ID)
	expectError(t, err, ErrNotFound)
	f.db.HcmAssignment.Update().SetTenantID(int64(other.ID)).ExecX(f.ctx)
	_, err = One(f.ctx, f.db, scope, b.user.ID)
	expectError(t, err, ErrNotFound)
}
