// 成员改配的区间关闭、历史保留和跨对象隔离验收。
package memberwrite

import (
	"testing"
	"time"

	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmassignment"
	"go-wind-admin/app/admin/service/internal/data/ent/membershiprole"
)

// seedAssignment 直接建立一条合成历史或开放分配。
func seedAssignment(t *testing.T, f *fixture, in Input) *ent.HcmAssignment {
	t.Helper()
	return f.db.HcmAssignment.Create().SetTenantID(in.TenantID).SetBookID(in.BookID).
		SetMembershipID(in.MembershipID).SetRoleID(in.RoleID).SetBindingID(in.BindingID).
		SetAssignedBy(in.ActorID).SetReason(in.Reason).SetValidFrom(in.From).SetValidUntil(in.Until).SaveX(f.ctx)
}

// seedScope 为既有分配建立一条关联范围。
func seedScope(t *testing.T, f *fixture, in Input, assignmentID int64) *ent.HcmMemberScope {
	t.Helper()
	scope := in.Scopes[0]
	return f.db.HcmMemberScope.Create().SetTenantID(in.TenantID).SetBookID(in.BookID).
		SetAssignmentID(assignmentID).SetGrantID(scope.GrantID).SetRoleID(in.RoleID).SetScopeKind(scope.Kind).
		SetScopeKey(scope.Key).SetSourceVersion(scope.Source).SetReason(in.Reason).SetDateFrom(scope.DateFrom).
		SetDateTo(scope.DateTo).SetValidFrom(in.From).SetValidUntil(in.Until).SaveX(f.ctx)
}

// seedProjection 建立待复用的唯一平台成员角色关联。
func seedProjection(t *testing.T, f *fixture, in Input, from Input) *ent.MembershipRole {
	t.Helper()
	return f.db.MembershipRole.Create().SetTenantID(uint32(in.TenantID)).SetMembershipID(uint32(in.MembershipID)).
		SetRoleID(uint32(in.RoleID)).SetStartAt(from.From).SetEndAt(from.Until).SetAssignedAt(from.At).
		SetAssignedBy(uint32(from.ActorID)).SetStatus(membershiprole.StatusActive).SaveX(f.ctx)
}

// TestApplyReplacesOnlyTargetOpenAssignments 核对只替换同账套同成员同角色的未结束段。
func TestApplyReplacesOnlyTargetOpenAssignments(t *testing.T) {
	f := newFixture(t)
	base := f.validInput()
	current, future, history := replacementInputs(f, base)
	oldCurrent := seedAssignment(t, f, current)
	oldFuture := seedAssignment(t, f, future)
	oldHistory := seedAssignment(t, f, history)
	currentScope := seedScope(t, f, current, oldCurrent.ID)
	futureScope := seedScope(t, f, future, oldFuture.ID)
	historyScope := seedScope(t, f, history, oldHistory.ID)
	others := seedOtherAssignments(t, f, base)
	projection := seedProjection(t, f, base, current)
	id, err := f.apply(t, base)
	expectError(t, err, nil)
	assertReplacement(t, f, base, id, oldCurrent.ID, oldFuture.ID, oldHistory.ID)
	assertScopeRevocation(t, f, currentScope.ID, true)
	assertScopeRevocation(t, f, futureScope.ID, true)
	assertScopeRevocation(t, f, historyScope.ID, false)
	assertOthersOpen(t, f, others)
	assertReusedProjection(t, f, base, projection.ID)
}

// replacementInputs 返回当前、预约和已经到期的三条目标分配参数。
func replacementInputs(f *fixture, base Input) (Input, Input, Input) {
	current, future, history := base, base, base
	current.From, current.Until = f.at.Add(-2*time.Hour), f.at.Add(10*time.Hour)
	future.From, future.Until = f.at.Add(24*time.Hour), f.at.Add(48*time.Hour)
	history.From, history.Until = f.at.Add(-48*time.Hour), f.at.Add(-24*time.Hour)
	return current, future, history
}

// seedOtherAssignments 建立其他账套、角色和成员的开放分配。
func seedOtherAssignments(t *testing.T, f *fixture, base Input) []*ent.HcmAssignment {
	t.Helper()
	book, role, member := base, base, base
	book.BookID++
	role.RoleID++
	member.MembershipID++
	return []*ent.HcmAssignment{seedAssignment(t, f, book), seedAssignment(t, f, role), seedAssignment(t, f, member)}
}

// assertReplacement 核对旧开放段撤销、历史不改写且新分配单独追加。
func assertReplacement(t *testing.T, f *fixture, in Input, id int64, oldIDs ...int64) {
	t.Helper()
	// 当前和预约撤销，已到期历史保持不变。
	for i, oldID := range oldIDs {
		assertAssignmentRevocation(t, f, oldID, i < 2, f.at)
	}
	if id == oldIDs[0] || id == oldIDs[1] || id == oldIDs[2] {
		t.Fatalf("改配复用了历史分配：%d", id)
	}
	count := f.db.HcmAssignment.Query().Where(hcmassignment.TenantID(in.TenantID), hcmassignment.BookID(in.BookID),
		hcmassignment.MembershipID(in.MembershipID), hcmassignment.RoleID(in.RoleID)).CountX(f.ctx)
	if count != 4 {
		t.Fatalf("目标分配历史数量错误：%d", count)
	}
}

// assertAssignmentRevocation 核对分配是否恰好在本轮时刻撤销。
func assertAssignmentRevocation(t *testing.T, f *fixture, id int64, revoked bool, at time.Time) {
	t.Helper()
	row := f.db.HcmAssignment.GetX(f.ctx, id)
	if revoked && (row.RevokedAt == nil || !row.RevokedAt.Equal(at)) {
		t.Fatalf("分配 %d 未按要求撤销：%+v", id, row)
	}
	if !revoked && row.RevokedAt != nil {
		t.Fatalf("分配 %d 被误撤销：%+v", id, row)
	}
}

// assertScopeRevocation 核对关联范围随目标分配关闭。
func assertScopeRevocation(t *testing.T, f *fixture, id int64, revoked bool) {
	t.Helper()
	row := f.db.HcmMemberScope.GetX(f.ctx, id)
	if (row.RevokedAt != nil) != revoked {
		t.Fatalf("范围 %d 撤销状态错误：%+v", id, row)
	}
}

// assertOthersOpen 核对其他账套、角色和成员均未受影响。
func assertOthersOpen(t *testing.T, f *fixture, rows []*ent.HcmAssignment) {
	t.Helper()
	// 已加载的其他对象逐条回读撤销状态。
	for _, row := range rows {
		assertAssignmentRevocation(t, f, row.ID, false, f.at)
	}
}

// assertReusedProjection 核对唯一行复用，开始结束由其他账套与新分配共同决定。
func assertReusedProjection(t *testing.T, f *fixture, in Input, id uint32) {
	t.Helper()
	row := f.db.MembershipRole.GetX(f.ctx, id)
	if row.Status != membershiprole.StatusActive || row.StartAt == nil || !row.StartAt.Equal(in.From) ||
		row.EndAt == nil || !row.EndAt.Equal(in.Until) {
		t.Fatalf("改配后的平台投影错误：%+v", row)
	}
}
