// 由真实免占入职开始转全职，追溯涉及的已结束兼岗也要按交集占用。
package server_test

import (
	"fmt"
	"testing"
	"time"

	"go-wind-admin/app/admin/service/internal/data/ent"
	u "go-wind-admin/app/admin/service/internal/data/ent/hcmperseat"
	s "go-wind-admin/app/admin/service/internal/data/ent/hcmpersegment"
	use "go-wind-admin/app/admin/service/internal/data/ent/hcmperstaffuse"
	h "go-wind-admin/app/admin/service/internal/data/ent/hcmperterm"
)

// TestPER0046FormalFullTime 转全职不重开工作和试用，独立占编的兼岗只补实际交集。
func TestPER0046FormalFullTime(t *testing.T) {
	a := beginMove7(t, formalApplicant0037{Relation: "LABOR", Exempt: true, Reason: "临时服务经批准免占"})
	a.post7(t, 4001, true)
	a.assignment7(t, false)
	a.term7(t, "relation_change")
	status := a.axis7("STATUS")
	a.advance7(t, 1)
	a.apply7(t, a.part7(t, false))
	// 办理时兼岗已经到期，追溯到它的末日仍要补一天实占。
	a.advance7(t, 3)
	a.reload7()
	q := a.action7(2)
	q["relation"], q["occupy"] = "FULL_TIME", false
	a.reader.call(t, relationChange46, q, 400)
	q["occupy"] = true
	sent := a.send7(t, relationChange46, q)
	a.reservation7(t, "HELD")
	a.apply7(t, sent)
	a.reservation7(t, "USED")
	a.fullTime7(t, status)
}

// term7 只通过正式权限授予行动，调薪额外要求工资阅读和批准。
func (a *formalMove7) term7(t *testing.T, action string) {
	t.Helper()
	a.grant7(t, a.reader, action, "a")
	a.grant7(t, a.checker, "term_approve", "a")
	if action == "pay_change" {
		a.grant7(t, a.checker, "pay_approve", "a")
	}
	a.rule7(t, "term", "")
}

// reload7 前一笔生效后，用新的工作版本办理下一笔。
func (a *formalMove7) reload7() {
	a.job = a.db.Client.HcmPerEmployment.GetX(a.ctx, a.job.ID)
}

// axis7 只取当前工作的未替换、未结束期间。
func (a *formalMove7) axis7(axis string) *ent.HcmPerTerm {
	return a.db.Client.HcmPerTerm.Query().Where(h.EmploymentID(a.job.ID), h.Axis(axis), h.ReplacedByIsNil(), h.ValidUntilIsNil()).OnlyX(a.ctx)
}

// reservation7 预占和转实期间完全一致，禁止重复占用或漏掉已结束的兼职。
func (a *formalMove7) reservation7(t *testing.T, state string) {
	t.Helper()
	db, ctx := a.db.Client, a.ctx
	rows := db.HcmPerSeat.Query().Where(u.StateIn("HELD", "USED"), u.QuotaKeyIn("quota1", "quota2"), u.ValidFromGTE(a.entry.AddDate(0, 0, 1))).Order(u.ByQuotaKey()).AllX(ctx)
	if len(rows) != 2 || rows[0].QuotaKey != "quota1" || rows[1].QuotaKey != "quota2" || rows[0].ValidUntil != nil || rows[1].ValidUntil == nil || rows[1].ValidUntil.Format(time.DateOnly) != a.date7(3) {
		t.Fatal("转全职实际差额或截止日不符", len(rows))
	}
	for _, r := range rows {
		if r.ValidFrom.Format(time.DateOnly) != a.date7(2) || r.State != state || (r.SegmentID != nil) != (state == "USED") {
			t.Fatal("预占或实占时段、状态不符")
		}
	}
	a.bound7(t, state, rows)
}

// bound7 批准前仍是原免占状态，实际占用后两片分别对应各自岗位。
func (a *formalMove7) bound7(t *testing.T, state string, rows []*ent.HcmPerSeat) {
	t.Helper()
	posts := a.db.Client.HcmPerSegment.Query().Where(s.EmploymentID(a.job.ID), s.SeatExempt(false)).Order(s.ByQuotaKey()).AllX(a.ctx)
	if state == "HELD" && len(posts) != 0 || state == "USED" && (len(posts) != 2 || posts[0].ID != *rows[0].SegmentID || posts[1].ID != *rows[1].SegmentID) {
		t.Fatal("审批前改动岗位或实占未按岗绑定")
	}
}

// fullTime7 原状态行和工号保持，原免占证明仅在历史区间保留。
func (a *formalMove7) fullTime7(t *testing.T, old *ent.HcmPerTerm) {
	t.Helper()
	db, ctx := a.db.Client, a.ctx
	cur := a.axis7("RELATION")
	prev := db.HcmPerTerm.Query().Where(h.EmploymentID(a.job.ID), h.Axis("RELATION"), h.ValueKey("LABOR")).OnlyX(ctx)
	if cur.ValueKey != "FULL_TIME" || cur.ValidFrom.Format(time.DateOnly) != a.date7(2) || prev.ValidUntil == nil || !prev.ValidUntil.Equal(cur.ValidFrom) || !prev.ValidFrom.Equal(a.entry) {
		t.Fatal("用工关系未在核准日正确切换")
	}
	// 入职和原有试用不随全职转占重置。
	job := db.HcmPerEmployment.GetX(ctx, a.job.ID)
	st := a.axis7("STATUS")
	if job.EmploymentNo != a.job.EmploymentNo || job.PersonID != a.job.PersonID || !job.ValidFrom.Equal(a.entry) || st.ID != old.ID || st.ValueKey != old.ValueKey || fmt.Sprint(st.PlannedUntil) != fmt.Sprint(old.PlannedUntil) {
		t.Fatal("重开工作或改变原状态、试用")
	}
	number := db.HcmPerStaffUse.Query().Where(use.EmploymentID(job.ID), use.ReplacedByIsNil()).OnlyX(ctx)
	if number.ValidUntil != nil || !number.ValidFrom.Equal(a.entry) || number.PersonID != job.PersonID {
		t.Fatal("原工号使用期间被重开")
	}
	// 原因凭证仅属于原段。
	count := db.HcmPerSegment.Query().Where(s.EmploymentID(job.ID), s.SeatExempt(true), s.ExemptRefNotNil(), s.ValidUntil(cur.ValidFrom)).CountX(ctx)
	if count != 2 {
		t.Fatal("原免占依据未按期保留")
	}
}

// TestPER0046FormalCarry 实习原岗已占名额，转全职仅续接类型，不能再预占或改派原实占。
func TestPER0046FormalCarry(t *testing.T) {
	a := beginMove7(t, formalApplicant0037{Relation: "INTERN"})
	a.term7(t, "relation_change")
	main := a.segment7("PRIMARY")
	db, ctx := a.db.Client, a.ctx
	seat := db.HcmPerSeat.Query().Where(u.SegmentID(main.ID)).OnlyX(ctx)
	a.advance7(t, 1)
	q := a.action7(1)
	q["relation"], q["occupy"] = "FULL_TIME", true
	sent := a.send7(t, relationChange46, q)
	if db.HcmPerSeat.Query().Where(u.State("HELD")).ExistX(ctx) || a.axis7("RELATION").ValueKey != "INTERN" {
		t.Fatal("原岗被重复预占或类型提前生效")
	}
	// 实占键、原始起日和版本均保持。
	a.apply7(t, sent)
	next := db.HcmPerSeat.Query().Where(u.SegmentID(main.ID)).OnlyX(ctx)
	if a.axis7("RELATION").ValueKey != "FULL_TIME" || a.segment7("PRIMARY").ID != main.ID || seat.ID != next.ID || next.Version != seat.Version || next.State != "USED" || !next.ValidFrom.Equal(a.entry) || next.ValidUntil != nil {
		t.Fatal("原实占未沿用或出现多余任职段")
	}
}
