// 企业、成员、身份版本及账套隔离的验收。
package accountdirectory

import (
	"testing"
	"time"

	"go-wind-admin/app/admin/service/internal/data/ent"
)

// TestMemberAndEpochIsolation 只有当前有效成员且具备账号版本的用户可见。
func TestMemberAndEpochIsolation(t *testing.T) {
	f := newFixture(t)
	visible := f.addAccount(t, accountSpec{username: "visible", epoch: true})
	f.addAccount(t, accountSpec{username: "no-epoch"})
	f.addAccount(t, accountSpec{username: "disabled-member", member: "DISABLED", epoch: true})
	future, past := f.at.Add(time.Hour), f.at.Add(-time.Hour)
	f.addAccount(t, accountSpec{username: "future", start: &future, epoch: true})
	f.addAccount(t, accountSpec{username: "expired", end: &past, epoch: true})
	rows, total, err := List(f.ctx, f.db, f.scope(), Filter{})
	expectError(t, err, nil)
	if total != 1 || len(rows) != 1 || rows[0].ID != visible.user.ID {
		t.Fatalf("成员或版本隔离失败：%+v，total=%d", rows, total)
	}
}

// TestDeletedUserIsolation 软删除账号不得进入列表或详情。
func TestDeletedUserIsolation(t *testing.T) {
	f := newFixture(t)
	a := f.addAccount(t, accountSpec{username: "deleted", epoch: true})
	deleted := f.at.Add(-time.Minute)
	f.db.User.UpdateOneID(a.user.ID).SetDeletedAt(deleted).ExecX(f.ctx)
	rows, total, err := List(f.ctx, f.db, f.scope(), Filter{})
	expectError(t, err, nil)
	if total != 0 || len(rows) != 0 {
		t.Fatalf("软删除账号仍可见：%+v，total=%d", rows, total)
	}
	_, err = One(f.ctx, f.db, f.scope(), a.user.ID)
	expectError(t, err, ErrNotFound)
}

// TestCrossEnterpriseIsolation 同账号关联另一企业时禁止本企业管理。
func TestCrossEnterpriseIsolation(t *testing.T) {
	f := newFixture(t)
	visible := f.addAccount(t, accountSpec{username: "single", epoch: true})
	shared := f.addAccount(t, accountSpec{username: "shared", epoch: true})
	other := f.db.Tenant.Create().SetCode("tenant-b").SetName("乙企业").SetStatus("ON").SaveX(f.ctx)
	f.db.Membership.Create().SetTenantID(other.ID).SetUserID(shared.user.ID).SetStatus("ACTIVE").SaveX(f.ctx)
	rows, total, err := List(f.ctx, f.db, f.scope(), Filter{})
	expectError(t, err, nil)
	if total != 1 || len(rows) != 1 || rows[0].ID != visible.user.ID {
		t.Fatalf("跨企业成员冲突未隔离：%+v，total=%d", rows, total)
	}
	_, err = One(f.ctx, f.db, f.scope(), shared.user.ID)
	expectError(t, err, ErrNotFound)
}

// TestBookAndInputValidation 停用、异企账套及非法筛选均返回输入错误。
func TestBookAndInputValidation(t *testing.T) {
	f := newFixture(t)
	disabled := addBook(t, bookInput{db: f.db, ctx: f.ctx, tenantID: f.tenant.ID, status: "DISABLED"})
	other := f.db.Tenant.Create().SetCode("tenant-c").SetName("丙企业").SetStatus("ON").SaveX(f.ctx)
	foreign := addBook(t, bookInput{db: f.db, ctx: f.ctx, tenantID: other.ID, status: "ENABLED"})
	assertInvalidBook(t, f, disabled)
	assertInvalidBook(t, f, foreign)
	_, _, err := List(f.ctx, f.db, f.scope(), Filter{Status: "LOCKED"})
	expectError(t, err, ErrInvalid)
	_, _, err = List(f.ctx, f.db, f.scope(), Filter{PageSize: 101})
	expectError(t, err, ErrInvalid)
	_, err = One(f.ctx, f.db, f.scope(), 0)
	expectError(t, err, ErrInvalid)
}

// assertInvalidBook 对指定账套分别核对列表和详情拒绝。
func assertInvalidBook(t *testing.T, f *fixture, book *ent.HcmBook) {
	t.Helper()
	scope := f.scope()
	scope.BookID = book.ID
	_, _, err := List(f.ctx, f.db, scope, Filter{})
	expectError(t, err, ErrInvalid)
	_, err = One(f.ctx, f.db, scope, 1)
	expectError(t, err, ErrInvalid)
}
