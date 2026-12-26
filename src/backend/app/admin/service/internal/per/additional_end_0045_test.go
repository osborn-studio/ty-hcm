// 提前结束仅针对当前追加任职。提交、核准和跨日重试分别验证。
package per

import (
	"slices"
	"testing"

	"go-wind-admin/app/admin/service/internal/orgfacts"
)

// earlyPart 兼岗原止 24 日，申请将 23 日作为最后一天。
func earlyPart() AdditionalEnd {
	a := coverageAssignment()
	a.Kind, a.Segment, a.Period.Until = "PART_TIME", "extra", "2028-02-25"
	return AdditionalEnd{DispatchComplete: true, LockedComplete: true, Segment: a, Work: coverageTerm().Period, Submitted: "2028-02-23", LastDay: "2028-02-23"}
}

// additionalSeats 同单位从 25 日已安排给另一人，主岗不受影响。
func additionalSeats(q AdditionalEnd) []SeatPart {
	a := q.Segment
	return []SeatPart{
		{Job: a.Segment, Quota: a.Quota, Unit: 1, Period: a.Period},
		{Job: "other", Quota: a.Quota, Unit: 1, Period: orgfacts.Period{From: a.Period.Until}},
		{Job: "primary", Quota: "main", Unit: 1, Period: q.Work},
	}
}

// TestPER0045Release 原日相同不发单，提前一天只退该兼岗 24 日原占用。
func TestPER0045Release(t *testing.T) {
	q := earlyPart()
	rows := additionalSeats(q)
	before := slices.Clone(rows)
	expectNoRelease(t, q, "SUBMIT", "SUBMIT")
	q.LastDay = "2028-02-24"
	expectNoRelease(t, q, "SUBMIT", "UNCHANGED")
	q.LastDay = "2028-02-23"
	// 迟到 24 日仍可按原申请生效。
	plan, err := q.Plan("2028-02-24", "APPROVED", rows)
	want := rows[0]
	want.Period.From = "2028-02-24"
	if err != nil || plan.Action != "APPLY" || plan.Period.Until != want.Period.From || !slices.Equal(plan.Release, []SeatPart{want}) {
		t.Fatal("提前结束释放范围", plan, err)
	}
	if !slices.Equal(before, rows) {
		t.Fatal("改写原占用")
	}
}

// expectNoRelease 提交和只读结果不得产生退额。
func expectNoRelease(t *testing.T, q AdditionalEnd, stage, action string) {
	t.Helper()
	result, err := q.Plan(q.Submitted, stage, additionalSeats(q))
	if err != nil || result.Action != action || len(result.Release) != 0 {
		t.Fatal("不应释放", result, err)
	}
}

// TestPER0045Reject 不能延长、追填、结束尚未开始或已自然结束的段。
func TestPER0045Reject(t *testing.T) {
	for _, mutate := range []func(*AdditionalEnd){
		func(q *AdditionalEnd) { q.LastDay = "2028-02-26" }, func(q *AdditionalEnd) { q.LastDay = "2028-02-22" },
		func(q *AdditionalEnd) { q.Submitted = "2028-02-24" }, func(q *AdditionalEnd) { q.Submitted, q.LastDay = "2028-02-25", "2028-02-25" },
		func(q *AdditionalEnd) { q.Segment.Kind = "PRIMARY" }, func(q *AdditionalEnd) { q.Segment.Period.From = "2028-02-24" },
		func(q *AdditionalEnd) { q.Segment.Period.Until = ""; q.Work.Until = "2028-02-23" },
		func(q *AdditionalEnd) { q.LastDay = "" }, func(q *AdditionalEnd) { q.LastDay = "2028-02-30" },
	} {
		// 每笔新单只引入一个无效条件。
		q := earlyPart()
		mutate(&q)
		if _, err := q.Plan(q.Submitted, "SUBMIT", nil); err == nil {
			t.Fatal("错误受理", q)
		}
	}
}

// TestPER0045Late 越自然日后先核真实结果，未批退、已批另核终止，不能再释放。
func TestPER0045Late(t *testing.T) {
	q := earlyPart()
	for stage, want := range map[string]string{"PENDING": "RETURN", "APPROVED": "VERIFY_TERMINATION", "UNKNOWN": "CHECK", "APPLIED": "REPLAY"} {
		plan, err := q.Plan("2028-02-25", stage, additionalSeats(q))
		if err != nil || plan.Action != want || len(plan.Release) > 0 {
			t.Fatal("跨日处置", stage, plan, err)
		}
	}
	// 已有结果和未知尝试的优先级高于自然日期及当前锁。
	q.Locked = []orgfacts.Period{q.Segment.Period}
	expectNoRelease(t, q, "APPLIED", "REPLAY")
	expectNoRelease(t, q, "UNKNOWN", "CHECK")
}

// TestPER0045OpenEnd 没有原止日只释放次日起的实际占用，免占时没有可退的单位。
func TestPER0045OpenEnd(t *testing.T) {
	q := earlyPart()
	q.Segment.Period.Until = ""
	q.LastDay = "2028-02-29"
	expectNoRelease(t, q, "APPROVED", "WAIT")
	seats := additionalSeats(q)[:1]
	plan, err := q.Plan("2028-02-29", "APPROVED", seats)
	if err != nil || len(plan.Release) != 1 || plan.Release[0].Period != (orgfacts.Period{From: "2028-03-01"}) {
		t.Fatal("无止日切分", plan, err)
	}
	// 免占时期不推测原占用，短于工作上界的历史段也不能延长。
	plan, err = q.Plan("2028-03-01", "APPROVED", nil)
	if err != nil || plan.Action != "APPLY" || len(plan.Release) > 0 {
		t.Fatal("虚增免占额度", plan, err)
	}
}

// TestPER0045SupportEnd 支援提前结束次日起回原店，沿用同一派出份额，不释放编制。
func TestPER0045SupportEnd(t *testing.T) {
	q := earlyPart()
	parent, child := additionalSupport()
	q.Segment, q.Submitted, q.LastDay = child, "2028-02-27", "2028-02-27"
	plan, err := q.Plan(q.Submitted, "APPROVED", additionalSeats(q))
	if err != nil || plan.Period.Until != "2028-02-28" || len(plan.Release) > 0 {
		t.Fatal("提前结束支援", plan, err)
	}
	child.Period = plan.Period
	if got, err := SecondmentAt(parent, child, "2028-02-28"); err != nil || got != parent {
		t.Fatal("提前结束未回原店", got, err)
	}
}

// TestPER0045Dispatch 原岗仍在派出、预约或结果未明时先处理支援，解除后再核。
func TestPER0045Dispatch(t *testing.T) {
	q := earlyPart()
	loan := pendingCase(2, "SUPPORT", q.Segment.Employer)
	loan.ParentSegment = q.Segment.Segment
	loan.Period = orgfacts.Period{From: "2028-02-20", Until: "2028-02-24"}
	for _, stage := range []string{"PENDING", "APPROVED", "UNKNOWN", "EFFECTIVE"} {
		loan.Stage = stage
		q.Dispatch = []Matter{loan}
		if _, err := q.Plan(q.Submitted, "SUBMIT", nil); err == nil {
			t.Fatal("绕过派出支援", stage)
		}
	}
	// 结束日后才允许在该兼岗上办提前结束，别的派出岗不受影响。
	q.Dispatch[0].Period.Until = "2028-02-23"
	expectNoRelease(t, q, "SUBMIT", "SUBMIT")
	q.Dispatch[0].ParentSegment = "primary"
	q.Dispatch[0].Period.Until = "2028-02-24"
	expectNoRelease(t, q, "SUBMIT", "SUBMIT")
}

// TestPER0045Locks 锁期检查含所选末日和实际改写的每一天，不波及已分配给别人的日期。
func TestPER0045Locks(t *testing.T) {
	q := earlyPart()
	for _, day := range []string{"2028-02-23", "2028-02-24"} {
		lock, err := BusinessPeriod(day, day)
		if err != nil {
			t.Fatal(err)
		}
		q.Locked = []orgfacts.Period{lock}
		if _, err = q.Plan(q.Submitted, "APPROVED", additionalSeats(q)); err == nil {
			t.Fatal("漏锁日期", day)
		}
	}
	// 25 日已经归于其他人，其锁不应影响本岗。
	q.Locked = []orgfacts.Period{{From: "2028-02-25"}}
	expectNoRelease(t, q, "SUBMIT", "SUBMIT")
}

// TestPER0045Partial 同一岗先免后占只退后段实占，重叠依据不能重复退。
func TestPER0045Partial(t *testing.T) {
	q := earlyPart()
	q.Segment.Period.Until = "2028-03-01"
	row := additionalSeats(q)[0]
	row.Period.From = "2028-02-27"
	plan, err := q.Plan(q.Submitted, "APPROVED", []SeatPart{row})
	if err != nil || !slices.Equal(plan.Release, []SeatPart{row}) {
		t.Fatal("免占期间也退额", plan, err)
	}
	if _, err := q.Plan(q.Submitted, "APPROVED", []SeatPart{row, row}); err == nil {
		t.Fatal("重复释放")
	}
}

// TestPER0045Incomplete 漏装支援或锁期与已经核实没有记录不同。
func TestPER0045Incomplete(t *testing.T) {
	full := earlyPart()
	q := AdditionalEnd{Segment: full.Segment, Work: full.Work, Submitted: full.Submitted, LastDay: full.LastDay}
	if _, err := q.Plan(q.Submitted, "SUBMIT", nil); err != orgfacts.ErrMissing {
		t.Fatal("漏装仍准提交", err)
	}
}

// TestPER0045DispatchKind 调岗即使带父段号也不属于派出支援，应交给在办单核对。
func TestPER0045DispatchKind(t *testing.T) {
	q := earlyPart()
	move := pendingCase(2, "MOVE", q.Segment.Employer)
	move.ParentSegment = q.Segment.Segment
	q.Dispatch = []Matter{move}
	if _, err := q.Plan(q.Submitted, "SUBMIT", nil); err != orgfacts.ErrInvalid {
		t.Fatal("错误归类", err)
	}
}

// TestPER0045Empty 已查全为空时可办，缺任一来源都不按空集放行。
func TestPER0045Empty(t *testing.T) {
	q := earlyPart()
	expectNoRelease(t, q, "SUBMIT", "SUBMIT")
	for _, dispatch := range []bool{true, false} {
		q.DispatchComplete, q.LockedComplete = dispatch, !dispatch
		if _, err := q.Plan(q.Submitted, "SUBMIT", nil); err != orgfacts.ErrMissing {
			t.Fatal(dispatch, err)
		}
	}
}
