// 先变更用工类型再新增兼岗时，免占只能覆盖劳务的实际日期。
package per

import (
	"testing"

	"go-wind-admin/app/admin/service/internal/orgfacts"
)

// TestPER0046Limit 下一次已生效类型变更截断影响期，在办预约、同日及期间锁均不得覆盖。
func TestPER0046Limit(t *testing.T) {
	q, jobs := typeRequest(), conversionJobs()[:1]
	next := pendingCase(2, "TYPE", "A")
	next.Stage, next.Period.From = "EFFECTIVE", "2026-12-27"
	q.Matters = []Matter{next}
	q.Locked = []orgfacts.Period{next.Period}
	plan, err := q.Plan(jobs, conversionLimits(jobs), nil)
	if err != nil || plan.Relation.Period.Until != next.Period.From || len(plan.Seats.Add) != 1 || plan.Seats.Add[0].Period != plan.Relation.Period {
		t.Fatal("变更覆盖下一生效段", plan, err)
	}
	// 改写期内的锁、生效同日和在途预约分别拦截。
	q.Locked[0].From = "2026-12-26"
	expectTypeConflict(t, q)
	q.Locked = nil
	q.Matters[0].Stage = "APPROVED"
	expectTypeConflict(t, q)
	q.Matters[0].Stage, q.Matters[0].Period.From = "EFFECTIVE", "2026-12-23"
	expectTypeConflict(t, q)
}

// expectTypeConflict 所有拦截均无预留或退还。
func expectTypeConflict(t *testing.T, q RelationChange) {
	t.Helper()
	jobs := conversionJobs()[:1]
	got, err := q.Plan(jobs, conversionLimits(jobs), nil)
	if err == nil || len(got.Needs) != 0 || len(got.Seats.Release) > 0 {
		t.Fatal("未整单拦住", got, err)
	}
}

// TestPER0046Pending 双向核增减兼岗、支援和同日离职；已在前日结束的兼岗不影响。
func TestPER0046Pending(t *testing.T) {
	q := typeRequest()
	for _, kind := range []string{"ADD_PART", "END_PART", "SUPPORT", "EXIT"} {
		other := pendingCase(2, kind, "A")
		other.Period.Until = "2026-12-24"
		q.Matters = []Matter{other}
		expectTypeConflict(t, q)
		checkPair(t, q.Application, other, true)
	}
	// 变更日的前一天已结束，两个影响期相邻。
	old := pendingCase(3, "END_PART", "A")
	old.Period = orgfacts.Period{From: "2026-12-20", Until: "2026-12-23"}
	q.Matters = []Matter{old}
	jobs := conversionJobs()[:1]
	if _, err := q.Plan(jobs, conversionLimits(jobs), nil); err != nil {
		t.Fatal("不相交也被拦截", err)
	}
}

// splitRelations 同一工作 23 日转全职，类型依据故意逆序。
func splitRelations() []RelationWindow {
	return []RelationWindow{
		{Kind: "FULL_TIME", Period: orgfacts.Period{From: "2026-12-23"}},
		{Kind: "LABOR", Period: orgfacts.Period{From: "2026-12-01", Until: "2026-12-23"}},
	}
}

// TestPER0046Reverse 反向补兼岗按两段核实，23 日起须实际占用，旧免占不能带入。
func TestPER0046Reverse(t *testing.T) {
	part := relationJob("part", "2026-12-19", "")
	if _, err := PartTimeSeats(part, splitRelations(), nil); err == nil {
		t.Fatal("跨全职免占")
	}
	part.Exempt, part.Reason = false, ""
	early := SeatExemption{Period: orgfacts.Period{From: part.Period.From, Until: "2026-12-23"}, Reason: "approved"}
	needs, err := PartTimeSeats(part, splitRelations(), []SeatExemption{early})
	if err != nil || len(needs) != 2 || !needs[0].Labor || !needs[0].Exempt || needs[0].Period != early.Period {
		t.Fatal("前段劳务免占", needs, err)
	}
	// 后段必须占用一个单位，保留原兼岗份额。
	delta, err := PlanSeats(needs, conversionLimits([]SeatNeed{part}), nil)
	if err != nil || len(delta.Add) != 1 || delta.Add[0].Period != splitRelations()[0].Period || needs[1].FTE != part.FTE {
		t.Fatal("后段没有补足", delta, err)
	}
}

// TestPER0046ReverseGap 缺日、重叠、未知类型、免占覆盖越界均拒绝。
func TestPER0046ReverseGap(t *testing.T) {
	part := relationJob("part", "2026-12-19", "2026-12-26")
	part.Exempt, part.Reason = false, ""
	for _, day := range []string{"2026-12-22", "2026-12-24"} {
		types := splitRelations()
		types[0].Period.From = day
		if _, err := PartTimeSeats(part, types, nil); err == nil {
			t.Fatal("类型期间不唯一", day)
		}
	}
	checkExemptWindow(t, part)
}

// checkExemptWindow 兼岗已经被实际覆盖，也要核免占理由和类型。
func checkExemptWindow(t *testing.T, part SeatNeed) {
	t.Helper()
	types := splitRelations()
	types[1].Kind = "UNKNOWN"
	if _, err := PartTimeSeats(part, types, nil); err == nil {
		t.Fatal("未知类型")
	}
	bad := SeatExemption{Period: orgfacts.Period{From: part.Period.From, Until: "2026-12-24"}, Reason: "ref"}
	if _, err := PartTimeSeats(part, splitRelations(), []SeatExemption{bad}); err == nil {
		t.Fatal("越过劳务有效期")
	}
}

// TestPER0046Support 已生效的派出支援仍和改写期间相交时，不能通过漏传在办单绕过。
func TestPER0046Support(t *testing.T) {
	q, jobs := typeRequest(), conversionJobs()
	jobs[5].Period.Until = "2026-12-24"
	if _, err := q.Plan(jobs, conversionLimits(jobs), nil); err == nil {
		t.Fatal("切断支援父段")
	}
	// 截止在变更日前一天时，既不阻挡也不新增接收店占用。
	jobs[5].Period.Until = "2026-12-23"
	plan, err := q.Plan(jobs, conversionLimits(jobs), nil)
	if err != nil || len(plan.Seats.Add) != 4 {
		t.Fatal("支援重复计入", err, plan.Seats)
	}
}
