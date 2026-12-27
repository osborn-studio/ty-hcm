// 已结束的兼职也按全职影响期逐一补足，原行和历史证据保持不变。
package perstore

import (
	"slices"
	"testing"

	"go-wind-admin/app/admin/service/internal/per"
)

// TestPER0032Retro 转全职追溯至下一实际变更，含同日结束和已结束的兼岗。
func TestPER0032Retro(t *testing.T) {
	main, part := jobNeed(), jobNeed()
	main.Period.From = "2026-12-01"
	part.Job, part.Kind, part.Labor, part.Exempt, part.Reason = "part", "PART_TIME", true, true, "劳务免占"
	part.Period = seatSpan("2026-12-24", "2026-12-26")
	date := seatSpan("2026-12-23", "2026-12-28")
	jobs := []per.SeatNeed{main, part}
	converted, err := per.FullTimeSeats(date, jobs)
	if err != nil || len(converted) != 2 || converted[0].Period != date || converted[1].Period != part.Period || converted[1].Exempt {
		t.Fatal(converted, err)
	}
	checkRetro(t, converted, jobs)
}

// checkRetro 原岗不重扣，已结束的兼岗仍需补足两日。
func checkRetro(t *testing.T, converted, jobs []per.SeatNeed) {
	t.Helper()
	part := jobs[1]
	old := []per.SeatPart{heldSeat("job", 1, "2026-12-01", "")}
	if d, err := per.PlanSeats(converted, []per.SeatLimit{seatLimit(1)}, old); err == nil || len(d.Add) > 0 {
		t.Fatal("历史缺额仍转全职")
	}
	d, err := per.PlanSeats(converted, []per.SeatLimit{seatLimit(2)}, old)
	if err != nil || len(d.Add) != 1 || d.Add[0].Period != part.Period || !jobs[1].Exempt {
		t.Fatal("历史变更窗口错误", d, err)
	}
}

// TestPER0032Boundaries 兼岗结束日为转全职首日须计一天，止于前一日和支援都不计。
func TestPER0032Boundaries(t *testing.T) {
	main, side, support := jobNeed(), jobNeed(), jobNeed()
	side.Kind, side.Job, side.Period = "PART_TIME", "part", seatSpan("2026-12-01", "2026-12-24")
	support.Kind, support.Job, support.Period.Until = "SECONDMENT", "support", "2026-12-30"
	rows, err := per.FullTimeSeats(main.Period, []per.SeatNeed{main, side, support})
	if err != nil || len(rows) != 2 || rows[1].Period != seatSpan("2026-12-23", "2026-12-24") {
		t.Fatal(rows, err)
	}
	side.Period.Until = "2026-12-23"
	rows, err = per.FullTimeSeats(main.Period, []per.SeatNeed{main, side})
	if err != nil || len(rows) != 1 {
		t.Fatal(rows, err)
	}
	// 缺主岗片段也不能提交。
	if _, err = per.FullTimeSeats(main.Period, []per.SeatNeed{side}); err == nil {
		t.Fatal("缺主岗")
	}
}

// TestPER0032Replacement 旧行分割后期间差额必须完全等于批准内容。
func TestPER0032Replacement(t *testing.T) {
	before := []per.SeatPart{heldSeat("a", 1, "2026-12-01", "")}
	orig := slices.Clone(before)
	after := []per.SeatPart{heldSeat("a", 1, "2026-12-01", "2026-12-23"), heldSeat("a", 1, "2026-12-26", "")}
	delta := per.SeatDelta{Release: []per.SeatPart{heldSeat("a", 1, "2026-12-23", "2026-12-26")}}
	if err := per.CheckSeatReplacement(before, after, delta); err != nil || !slices.Equal(before, orig) {
		t.Fatal("正确差额被拒或原行被改", err)
	}
	// 替代行偷换任职或缩短一天都不能通过。
	for _, change := range []func(*per.SeatPart){
		func(r *per.SeatPart) { r.Job = "b" }, func(r *per.SeatPart) { r.Period.From = "2026-12-25" },
		func(r *per.SeatPart) { r.Period.From = "2026-12-27" }, func(r *per.SeatPart) { r.Unit = 2 },
	} {
		wrong := slices.Clone(after)
		change(&wrong[1])
		if per.CheckSeatReplacement(before, wrong, delta) == nil {
			t.Fatal("缺口、重叠或冒用仍通过")
		}
	}
}

// TestPER0032MoveProof 旧新岗位各自不重叠，换岗当天允许等量退旧加新。
func TestPER0032MoveProof(t *testing.T) {
	old := heldSeat("a", 1, "2026-12-23", "")
	next := old
	next.Quota = "target"
	before, after := []per.SeatPart{old}, []per.SeatPart{next}
	d := per.SeatDelta{Release: before, Add: after}
	if err := per.CheckSeatReplacement(before, after, d); err != nil {
		t.Fatal("合法换岗替代被挡", err)
	}
	if err := per.CheckSeatReplacement(before, append(after, next), d); err == nil {
		t.Fatal("重复生效")
	}
}
