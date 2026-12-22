// 成员分配撤销、其他账套保留和预约投影验收。
package memberwrite

import (
	"testing"
	"time"

	"go-wind-admin/app/admin/service/internal/data/ent/hcmassignment"
	"go-wind-admin/app/admin/service/internal/data/ent/membershiprole"
	"go-wind-admin/app/admin/service/internal/roles"
)

// revokeSetup 聚合多阶段撤销验收的既有记录。
type revokeSetup struct {
	target     int64  // 目标账套分配
	remaining  int64  // 其他账套分配
	scope      int64  // 目标关联范围
	projection uint32 // 唯一平台投影
	otherBook  Input  // 其他账套参数
}

// TestApplyRevokePreservesOtherBookAndRequiresOpen 核对单账套撤销及末项撤销的投影。
func TestApplyRevokePreservesOtherBookAndRequiresOpen(t *testing.T) {
	f := newFixture(t)
	base := f.validInput()
	setup := newRevokeSetup(t, f, base)
	revoke := base
	revoke.Revoke, revoke.Scopes = true, nil
	setup.assertFirstRevoke(t, f, revoke)
	setup.assertRepeatRevoke(t, f, revoke)
	setup.assertLastRevoke(t, f)
}

// newRevokeSetup 建立两个账套的开放分配及唯一平台关联。
func newRevokeSetup(t *testing.T, f *fixture, base Input) revokeSetup {
	t.Helper()
	otherBook := base
	otherBook.BookID++
	otherBook.From, otherBook.Until = f.at.Add(-2*time.Hour), f.at.Add(48*time.Hour)
	target := seedAssignment(t, f, base)
	remaining := seedAssignment(t, f, otherBook)
	scope := seedScope(t, f, base, target.ID)
	projection := seedProjection(t, f, base, otherBook)
	return revokeSetup{target: target.ID, remaining: remaining.ID, scope: scope.ID,
		projection: projection.ID, otherBook: otherBook}
}

// assertFirstRevoke 核对单账套撤销不新增分配且保留其他账套。
func (s revokeSetup) assertFirstRevoke(t *testing.T, f *fixture, in Input) {
	t.Helper()
	id, err := f.apply(t, in)
	expectError(t, err, nil)
	if id != 0 {
		t.Fatalf("撤销返回了新分配标识：%d", id)
	}
	assertAssignmentRevocation(t, f, s.target, true, f.at)
	assertAssignmentRevocation(t, f, s.remaining, false, f.at)
	assertScopeRevocation(t, f, s.scope, true)
	assertTargetCount(t, f, in, 1)
	assertReusedProjection(t, f, s.otherBook, s.projection)
}

// assertRepeatRevoke 核对无旧开放分配时返回冲突且不追加历史。
func (s revokeSetup) assertRepeatRevoke(t *testing.T, f *fixture, in Input) {
	t.Helper()
	id, err := f.apply(t, in)
	expectError(t, err, roles.ErrConflict)
	if id != 0 {
		t.Fatalf("重复撤销返回了分配标识：%d", id)
	}
	assertTargetCount(t, f, in, 1)
}

// assertLastRevoke 核对末项撤销禁用唯一投影并采用本次撤销时刻。
func (s revokeSetup) assertLastRevoke(t *testing.T, f *fixture) {
	t.Helper()
	in := s.otherBook
	in.Revoke, in.Scopes = true, nil
	in.At = f.at.Add(time.Hour)
	id, err := f.apply(t, in)
	expectError(t, err, nil)
	if id != 0 {
		t.Fatalf("末项撤销返回了分配标识：%d", id)
	}
	assertDisabledProjection(t, f, s.projection, s.otherBook.From, in.At)
}

// assertTargetCount 核对撤销没有追加目标分配历史行。
func assertTargetCount(t *testing.T, f *fixture, in Input, want int) {
	t.Helper()
	count := f.db.HcmAssignment.Query().Where(hcmassignment.TenantID(in.TenantID), hcmassignment.BookID(in.BookID),
		hcmassignment.MembershipID(in.MembershipID), hcmassignment.RoleID(in.RoleID)).CountX(f.ctx)
	if count != want {
		t.Fatalf("撤销后的目标分配数量错误：%d，预期 %d", count, want)
	}
}

// assertDisabledProjection 核对没有剩余开放分配时复用行被禁用且结束于撤销时刻。
func assertDisabledProjection(t *testing.T, f *fixture, id uint32, from, end time.Time) {
	t.Helper()
	row := f.db.MembershipRole.GetX(f.ctx, id)
	if row.Status != membershiprole.StatusDisabled || row.StartAt == nil || !row.StartAt.Equal(from) ||
		row.EndAt == nil || !row.EndAt.Equal(end) {
		t.Fatalf("末项撤销后的平台投影错误：%+v", row)
	}
}

// TestApplyScheduledProjection 核对预约分配产生预约投影，不提前视为当前有效。
func TestApplyScheduledProjection(t *testing.T) {
	f := newFixture(t)
	in := f.validInput()
	in.From = f.at.Add(2 * time.Hour)
	in.Until = f.at.Add(26 * time.Hour)
	id, err := f.apply(t, in)
	expectError(t, err, nil)
	f.assertAssignment(t, id, in)
	f.assertProjection(t, in, membershiprole.StatusPending)
}
