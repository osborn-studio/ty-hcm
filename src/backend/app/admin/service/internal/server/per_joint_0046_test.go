// 用工类型与试用状态、工作占用和同日离职的联合回读。
package server_test

import (
	"testing"
	"time"

	"go-wind-admin/app/admin/service/internal/data/ent"
	b "go-wind-admin/app/admin/service/internal/data/ent/hcmperbasis"
	u "go-wind-admin/app/admin/service/internal/data/ent/hcmperseat"
	s "go-wind-admin/app/admin/service/internal/data/ent/hcmpersegment"
	"go-wind-admin/app/admin/service/internal/perstore"
)

// TestPER0046FormalTrialExit 试用到期后仍未转正的工作，变更和同日离职只能先办一单。
func TestPER0046FormalTrialExit(t *testing.T) {
	t.Run("变更先送", func(t *testing.T) { trialExit46(t, false) })
	t.Run("离职先送", func(t *testing.T) { trialExit46(t, true) })
}

// trialExit46 保留正式发单的起止日，不能从已过去的止日推断转正。
func trialExit46(t *testing.T, exitFirst bool) {
	a := beginMoveWithCatalog45(t, formalApplicant0037{Relation: "INTERN", TrialDays: 1}, signedExitCatalog78)
	a.term7(t, "relation_change")
	e := a.jointExit45(t, 3)
	a.advance7(t, 3)
	old := a.status44(t)
	typ := a.reader.call(t, relationChange46, a.fullTimeRequest46(), 200)
	exit := e.exitDraft45(t)
	// 离职审批占位与变更实办互斥。
	if exitFirst {
		e.approved52(t, a.compete45(t, exit, typ))
		if a.axis7("RELATION").ValueKey != "INTERN" {
			t.Fatal("离职送审后仍变更类型")
		}
	} else {
		a.apply7(t, a.compete45(t, typ, exit))
		if a.axis7("RELATION").ValueKey != "FULL_TIME" || a.db.Client.HcmPerExitCurrent.Query().ExistX(a.ctx) {
			t.Fatal("类型未生效或误办离职")
		}
	}
	a.checkTrial46(t, old)
}

// checkTrial46 核对原试用起止和转正状态。
func (a *formalMove7) checkTrial46(t *testing.T, old *ent.HcmPerTerm) {
	a.unchanged44(t, old)
	now := a.status44(t)
	if now.PlannedUntil == nil || now.PlannedUntil.Format(time.DateOnly) != a.date7(2) || !now.ValidFrom.Equal(a.entry) {
		t.Fatal("试用实际起日或计划终日改变")
	}
}

// TestPER0046FormalLabor 从全职转免占劳务，再核准免占并转回全职，原号和正式状态不变。
func TestPER0046FormalLabor(t *testing.T) {
	a := beginMove7(t, formalApplicant0037{})
	a.term7(t, "relation_change")
	old := a.seat44(t, a.segment7("PRIMARY").ID)
	a.advance7(t, 1)
	q := a.action7(1)
	q["relation"], q["occupy"] = "LABOR", false
	a.reader.call(t, relationChange46, q, 400)
	q["exemptReason"] = "合成临时劳务免占"
	sent := a.send7(t, relationChange46, q)
	if a.seat44(t, *old.SegmentID).Version != old.Version || a.axis7("RELATION").ValueKey != "FULL_TIME" {
		t.Fatal("送审提前退额或改类型")
	}
	// 仅在实际生效时退额。
	a.apply7(t, sent)
	after := a.db.Client.HcmPerSeat.GetX(a.ctx, old.ID)
	if after.State != "RELEASED" || after.ValidUntil == nil || after.ValidUntil.Format(time.DateOnly) != a.date7(1) {
		t.Fatal("全职实占未在生效日释放")
	}
	a.renewLabor46(t, a.laborPost46(t, 1))
}

// currentPost46 仅取本工作未截止的主岗。
func (a *formalMove7) currentPost46() *ent.HcmPerSegment {
	return a.db.Client.HcmPerSegment.Query().Where(s.EmploymentID(a.job.ID), s.Kind("PRIMARY"), s.ValidUntilIsNil(), s.ReplacedByIsNil()).OnlyX(a.ctx)
}

// laborPost46 抽取本段的真实核准依据，不能只写任职标记。
func (a *formalMove7) laborPost46(t *testing.T, day int) *ent.HcmPerSegment {
	post := a.currentPost46()
	if a.axis7("RELATION").ValueKey != "LABOR" || post.ValidFrom.Format(time.DateOnly) != a.date7(day) || !perstore.ExemptBasis(post, a.db.Client.HcmPerBasis.Query().Where(b.SegmentID(post.ID)).AllX(a.ctx)) ||
		a.db.Client.HcmPerSeat.Query().Where(u.SegmentID(post.ID)).ExistX(a.ctx) {
		t.Fatal("未形成免占依据或重复扣额")
	}
	return post
}

// renewLabor46 劳务再次明确核准免占保留历史，各段原因独立，转全职再按新段补额。
func (a *formalMove7) renewLabor46(t *testing.T, prior *ent.HcmPerSegment) {
	a.advance7(t, 2)
	a.reload7()
	q := a.action7(2)
	q["relation"], q["occupy"], q["exemptReason"] = "LABOR", false, "合成新劳务安排免占"
	a.apply7(t, a.send7(t, relationChange46, q))
	next := a.laborPost46(t, 2)
	if *next.ExemptRef == *prior.ExemptRef || a.db.Client.HcmPerSeat.Query().Where(u.SegmentID(prior.ID)).ExistX(a.ctx) {
		t.Fatal("免转免复用旧原因或多退编制")
	}
	// 免占续批和恢复实占属于不同生效日。
	a.advance7(t, 3)
	a.reload7()
	a.apply7(t, a.send7(t, relationChange46, a.fullTimeRequest46()))
	seat := a.seat44(t, a.currentPost46().ID)
	if seat.ValidFrom.Format(time.DateOnly) != a.date7(3) || a.axis7("STATUS").ValueKey != "REGULAR" || a.axis7("RELATION").ValueKey != "FULL_TIME" {
		t.Fatal("转回全职重复占编或重开试用")
	}
}

// TestPER0046FormalMixedSeats 同一工作同时有主岗与兼岗，转劳务只免主岗，转回仅补主岗。
func TestPER0046FormalMixedSeats(t *testing.T) {
	a := beginMove7(t, formalApplicant0037{})
	a.post7(t, 4001, true)
	a.assignment7(t, false)
	a.term7(t, "relation_change")
	a.advance7(t, 1)
	a.apply7(t, a.part7(t, true))
	part := a.segment7("PART_TIME")
	before := a.seat44(t, part.ID)
	a.onlyPrimary46(t)
	// 免占续批和恢复实占属于不同生效日。
	a.advance7(t, 3)
	a.reload7()
	sent := a.send7(t, relationChange46, a.fullTimeRequest46())
	if a.db.Client.HcmPerSeat.Query().Where(u.State("HELD")).OnlyX(a.ctx).QuotaKey != "quota1" {
		t.Fatal("补占范围错误")
	}
	a.apply7(t, sent)
	if now := a.seat44(t, part.ID); now.ID != before.ID || now.Version != before.Version || a.seat44(t, a.currentPost46().ID).ValidFrom.Format(time.DateOnly) != a.date7(3) {
		t.Fatal("转全职未保留兼岗实占或主岗未按日补额")
	}
}

// fullTimeRequest46 第三日统一转全职，明确占编，工作版取最近一次重读结果。
func (a *formalMove7) fullTimeRequest46() object {
	q := a.action7(3)
	q["relation"], q["occupy"] = "FULL_TIME", true
	return q
}

// onlyPrimary46 多段工作不依据顺序推断申请目标，错误段号拒绝。
func (a *formalMove7) onlyPrimary46(t *testing.T) {
	a.advance7(t, 2)
	a.reload7()
	q := a.action7(2)
	q["relation"], q["occupy"], q["exemptReason"] = "LABOR", false, "合成主岗劳务免占"
	a.reader.call(t, relationChange46, q, 409)
	q["exemptSegments"] = []string{"unrelated"}
	a.reader.call(t, relationChange46, q, 409)
	q["exemptSegments"] = []string{a.segment7("PRIMARY").SegmentNo}
	a.apply7(t, a.send7(t, relationChange46, q))
	a.laborPost46(t, 2)
}
