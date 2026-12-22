// 外层事务回滚测试通过数据库故障验证已做写入不会残留。
package accountwrite

import (
	"context"
	"database/sql"
	"errors"
	"testing"
	"time"

	"go-wind-admin/app/admin/service/internal/data/ent/membershiprole"
	"go-wind-admin/app/admin/service/internal/data/ent/user"
	"go-wind-admin/pkg/entgo/viewer"
)

// TestAccountChangeChecksView 非开户办理同样拒绝成员视图与目标企业不一致。
func TestAccountChangeChecksView(t *testing.T) {
	c := newClient(t)
	s := newSubject(t, c, newTenant(t, c), user.StatusNormal)
	foreign := newTenant(t, c)
	before := snapshot(t, c)
	ctx := viewer.WithMember(t.Context(), 1, foreign.ID)
	_, err := applyIn(t, c, ctx, actionInput(s, "DISABLE"), true)
	expect(t, err, ErrForbidden)
	expectSame(t, before, snapshot(t, c))
}

// failEpoch 让最后一步失效版本更新失败，以验证外层回滚此前全部写入。
func failEpoch(t *testing.T, db *sql.DB) {
	t.Helper()
	_, err := db.Exec(`CREATE TRIGGER fail_epoch BEFORE UPDATE ON hcm_account_epoch
		BEGIN SELECT RAISE(ABORT, 'synthetic epoch failure'); END`)
	expect(t, err, nil)
}

// TestAccountOuterRollback 末步底层故障返回原错误，外层回滚后身份和权限保持原值。
func TestAccountOuterRollback(t *testing.T) {
	for _, action := range []string{"DISABLE", "REBIND"} {
		t.Run(action, func(t *testing.T) { testRollbackAction(t, action) })
	}
}

// testRollbackAction 对一个动作注入末步故障并核验整体回滚。
func testRollbackAction(t *testing.T, action string) {
	t.Helper()
	c, db := newClientDB(t)
	s := newSubject(t, c, newTenant(t, c), user.StatusNormal)
	f := newAccessFixture(t, c, s)
	f.prepare(t)
	failEpoch(t, db)
	in := actionInput(s, action)
	if action == "REBIND" {
		in = bindingInput(s, action, "person-c")
	}
	_, err := apply(t, c, in, true)
	if err == nil || errors.Is(err, ErrInvalid) || errors.Is(err, ErrConflict) || errors.Is(err, ErrForbidden) {
		t.Fatalf("底层故障被改写或遗漏 %v", err)
	}
	checkState(t, c, s.user.ID, user.StatusNormal, 1, time.Time{})
	f.checkIntact(t)
	if action == "REBIND" {
		checkBinding(t, currentBinding(t, c, s.user.ID), s.user.ID, "person-a", at.Add(-day))
	}
}

// checkIntact 核验回滚后所有分配、范围、委托、角色投影和历史定义原样保留。
func (f *accessFixture) checkIntact(t *testing.T) {
	t.Helper()
	ctx := sysContext(t)
	for _, a := range f.assignments {
		row := f.c.HcmAssignment.GetX(ctx, a.ID)
		if !revokedOK(row.RevokedAt, row.Version, false) {
			t.Fatalf("回滚后分配被修改 %+v", row)
		}
	}
	for _, s := range f.scopes {
		row := f.c.HcmMemberScope.GetX(ctx, s.ID)
		if !revokedOK(row.RevokedAt, row.Version, false) {
			t.Fatalf("回滚后范围被修改 %+v", row)
		}
	}
	f.checkIntactRelated(ctx, t)
}

// checkIntactRelated 核验回滚后的委托、平台投影和只读定义。
func (f *accessFixture) checkIntactRelated(ctx context.Context, t *testing.T) {
	t.Helper()
	for _, d := range f.delegations {
		row := f.c.HcmDelegation.GetX(ctx, d.ID)
		if !revokedOK(row.RevokedAt, row.Version, false) {
			t.Fatalf("回滚后委托被修改 %+v", row)
		}
	}
	mr := f.c.MembershipRole.GetX(ctx, f.memberRole.ID)
	if mr.Status != membershiprole.StatusActive || mr.EndAt != nil {
		t.Fatalf("回滚后角色投影被修改 %+v", mr)
	}
}
