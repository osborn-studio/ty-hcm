// 实际入职核准的免占主岗也必须经过同一离职发起和批准。
package server_test

import (
	"testing"
	"time"

	b "go-wind-admin/app/admin/service/internal/data/ent/hcmperbasis"
	f "go-wind-admin/app/admin/service/internal/data/ent/hcmperfollowup"
	s "go-wind-admin/app/admin/service/internal/data/ent/hcmperseat"
	j "go-wind-admin/app/admin/service/internal/data/ent/hcmpersegment"
)

// TestPER0051FormalExempt 劳务免占经同一企业密钥核实，确认时不得给上级退额。
func TestPER0051FormalExempt(t *testing.T) {
	a := newFormalExit52(t, formalApplicant0037{Relation: "LABOR", Exempt: true, Reason: "经核准的短期劳务不占编"})
	db, ctx := a.db.Client, a.ctx
	p := db.HcmPerSegment.Query().Where(j.EmploymentID(a.job.ID), j.Kind("PRIMARY")).OnlyX(ctx)
	q := db.HcmPerBasis.Query().Where(b.SegmentID(p.ID), b.Kind("QUOTA")).OnlyX(ctx)
	if !p.SeatExempt || p.ExemptRef == nil || q.RevisionID != p.RevisionID || q.Evidence == "" || db.HcmPerSeat.Query().Where(s.SegmentID(p.ID)).ExistX(ctx) {
		t.Fatal("正式劳务主岗未留核准免占原件")
	}
	a.grant52(t, a.account, "confirm_exit")
	a.issue52(t)
	a.confirm51(t)
	// 原件不因正式确认而被换成其他核准或其他段的实占。
	end := a.last.AddDate(0, 0, 1)
	now := db.HcmPerSegment.GetX(ctx, p.ID)
	after := db.HcmPerBasis.GetX(ctx, q.ID)
	if now.ExemptRef == nil || *now.ExemptRef != *p.ExemptRef || now.ValidUntil == nil || !now.ValidUntil.Equal(end) || after.Digest != q.Digest || after.ValidUntil == nil || !after.ValidUntil.Equal(end) {
		t.Fatal("离职改写了原免占核准或未结束任职")
	}
	a.noRelease51(t, end)
}

// confirm51 截止前与缺少停权回执时拒绝确认；后台同一处理器停权后由独立获权的人确认。
func (a *formalExit52) confirm51(t *testing.T) object {
	t.Helper()
	q := entryAction(a.ready, "CONFIRM_EXIT")
	a.checker.call(t, approvalPath+"preview", q, 409)
	a.cutByJob52(t)
	done := approvalConfirm(t, a.checker, q)
	again := a.checker.call(t, approvalPath+"change", q, 200)
	if done["execution"] != "APPLIED" || again["executionVersion"] != done["executionVersion"] {
		t.Fatal("专用确认未执行或重试改变执行版本")
	}
	return done
}

// noRelease51 工作按本企业日结束，免占无可释放席位，交接仅一次。
func (a *formalExit52) noRelease51(t *testing.T, end time.Time) {
	t.Helper()
	db, ctx := a.db.Client, a.ctx
	job := db.HcmPerEmployment.GetX(ctx, a.job.ID)
	if job.ExitRef == nil || job.ValidUntil == nil || !job.ValidUntil.Equal(end) || db.HcmPerSeat.Query().Where(s.Or(s.RevisionID(a.job.RevisionID), s.State("RELEASED"))).ExistX(ctx) {
		t.Fatal("免占确认产生虚构退额或影响上级实占")
	}
	a.checkExitItems51(t)
}

// checkExitItems51 一次正式报到已登记一项出勤，离职只新增本工作的七项待核交接。
func (a *formalExit52) checkExitItems51(t *testing.T) {
	t.Helper()
	db, ctx := a.db.Client, a.ctx
	all := db.HcmPerFollowup.Query()
	attendance := all.Clone().Where(f.RevisionID(a.job.RevisionID), f.Kind("ATTENDANCE"), f.ArrivalIDNotNil()).CountX(ctx)
	if attendance != 1 || all.Clone().CountX(ctx) != len(exitList())+1 {
		t.Fatal("原报到跟进缺失或出现重复跟进")
	}
	// 核实每个离职事项均归本工作且保持未结，不能用报到项抵数。
	pending := all.Where(f.EmploymentID(a.job.ID), f.ArrivalIDIsNil(), f.Status("VERIFY"), f.Routing("MANUAL"), f.ClosedAtIsNil()).CountX(ctx)
	if db.HcmPerHandoff.Query().CountX(ctx) != len(exitList()) || pending != len(exitList()) || pending != 7 {
		t.Fatal("交接和跟进未逐项登记")
	}
}
