// 撤销与指定交接验收，真实读取写入后的管理覆盖并确认历史未删除。
package adminwrite_test

import (
	"testing"
	"time"

	"go-wind-admin/app/admin/service/internal/adminscope"
	"go-wind-admin/app/admin/service/internal/adminwrite"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmassignment"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmmemberscope"
	"go-wind-admin/app/admin/service/internal/roles"
)

// end 建立仅指定生效时间、不续权的退出意图。
func (f fixture) end(action string, at time.Time) adminwrite.Input {
	in := f.in
	in.Action, in.From, in.Until = action, at, time.Time{}
	return in
}

// TestCancel 立即取消未生效预约，保留原预约历史，不能重复撤销。
func TestCancel(t *testing.T) {
	f := prepare(t, memory(t))
	f.apply(t, f.in, nil)
	in := f.end("REMOVE", f.in.Now)
	f.apply(t, in, nil)
	f.apply(t, in, roles.ErrConflict)
	f.closed(t, in.Target.MembershipID, in.Now)
	// 初始管理人的权限不得受影响。
	rows, err := adminscope.Timeline(f.ctx, f.db, in.Actor.TenantID, in.Now)
	expect(t, err, nil)
	if len(rows) != 1 || rows[0].UserID != in.Actor.UserID || !rows[0].End.Equal(f.in.Until) {
		t.Fatal(rows)
	}
}

// closed 回读原分配和成员范围，撤销只能缩短有效期。
func (f fixture) closed(t *testing.T, member uint32, at time.Time) {
	t.Helper()
	a := f.db.HcmAssignment.Query().Where(hcmassignment.MembershipID(int64(member)), hcmassignment.BookID(f.in.Actor.BookID),
		hcmassignment.RoleID(int64(f.roleID))).OnlyX(f.ctx)
	s := f.db.HcmMemberScope.Query().Where(hcmmemberscope.AssignmentID(a.ID)).OnlyX(f.ctx)
	// 原截止、撤销时刻及版本逐项核验。
	if a.RevokedAt == nil || s.RevokedAt == nil || !a.RevokedAt.Equal(at) || !s.RevokedAt.Equal(at) ||
		a.Version != 2 || s.Version != 2 || !a.ValidUntil.Equal(f.in.Until) || !s.ValidUntil.Equal(f.in.Until) {
		t.Fatal("撤销历史或版本不符")
	}
}

// TestHandover 接替人晚到一秒拒绝，准时生效允许，以账套管理时段为准。
func TestHandover(t *testing.T) {
	verifyHandover(t, prepare(t, memory(t)))
}

// verifyHandover 在不同数据库验证边界和回滚。
func verifyHandover(t *testing.T, f fixture) {
	f.apply(t, f.in, nil)
	in := f.end("HANDOVER", f.in.From)
	f.apply(t, f.end("HANDOVER", in.From.Add(-time.Second)), adminwrite.ErrGap)
	f.apply(t, in, nil)
	f.closed(t, in.Actor.MembershipID, in.From)
	// 交接前后边界不得偏移，也不可以自动延长截止。
	rows, err := adminscope.Timeline(f.ctx, f.db, in.Actor.TenantID, in.Now)
	expect(t, err, nil)
	if len(rows) != 2 || rows[0].UserID != in.Actor.UserID || !rows[0].End.Equal(in.From) ||
		rows[1].UserID != in.Target.ID || !rows[1].Start.Equal(in.From) || !rows[1].End.Equal(f.in.Until) {
		t.Fatal(rows)
	}
}

// TestShortHandover 接替当刻虽有效，提前到期使原覆盖末尾失管，整笔交接回滚。
func TestShortHandover(t *testing.T) {
	f := prepare(t, memory(t))
	in := f.in
	in.From, in.Until = in.Now, in.Until.Add(-time.Second)
	f.apply(t, in, nil)
	f.apply(t, f.end("HANDOVER", in.Now), adminwrite.ErrGap)
	// 即使交接失败，原管理人也应保留至原定时刻。
	a := f.db.HcmAssignment.Query().Where(hcmassignment.MembershipID(int64(in.Actor.MembershipID))).OnlyX(f.ctx)
	if a.RevokedAt != nil || a.Version != 1 {
		t.Fatal("交接失败后原权限被改变")
	}
}

// TestNaturalHandover 允许在本人自然到期时恰好接替，不能再次登记该交接。
func TestNaturalHandover(t *testing.T) {
	f := prepare(t, memory(t))
	f.db.HcmAssignment.Update().SetValidUntil(f.in.From).ExecX(f.ctx)
	f.db.HcmMemberScope.Update().SetValidUntil(f.in.From).ExecX(f.ctx)
	f.apply(t, f.in, nil)
	cmd := f.end("HANDOVER", f.in.From)
	f.apply(t, cmd, nil)
	f.apply(t, cmd, roles.ErrConflict)
	prev := f.db.HcmAssignment.Query().Where(hcmassignment.MembershipID(int64(cmd.Actor.MembershipID))).OnlyX(f.ctx)
	if !prev.ValidUntil.Equal(f.in.From) {
		t.Fatal("原始自然截止被意外改写")
	}
}
