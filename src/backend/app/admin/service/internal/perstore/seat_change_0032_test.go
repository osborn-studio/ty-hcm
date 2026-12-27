// 占免转换、改期及换岗只按申请影响的日期计算，不删除或挪用原行。
package perstore

import (
	"slices"
	"testing"

	"go-wind-admin/app/admin/service/internal/per"
)

// TestPER0032Conversions 在原岗四种占免转换各核一次。
func TestPER0032Conversions(t *testing.T) {
	for _, was := range []bool{false, true} {
		for _, now := range []bool{false, true} {
			req := jobNeed()
			req.Labor, req.Exempt, req.Reason = true, !now, "核准"
			var rows []per.SeatPart
			// 从旧占用和目标占用分别推导应增、应退数量。
			if was {
				rows = []per.SeatPart{heldSeat("job", 1, req.Period.From, "")}
			}
			d, err := per.PlanSeats([]per.SeatNeed{req}, []per.SeatLimit{seatLimit(1)}, rows)
			if err != nil || (len(d.Add) == 1) != (!was && now) || (len(d.Keep) == 1) != (was && now) || (len(d.Release) == 1) != (was && !now) {
				t.Fatalf("原占 %v，新占 %v，结果 %+v %v", was, now, d, err)
			}
		}
	}
}

// TestPER0032Reschedule 仅占提前的两天，重试不再加占，推迟至新日期才退旧段。
func TestPER0032Reschedule(t *testing.T) {
	req := jobNeed()
	rows := []per.SeatPart{heldSeat("job", 1, "2026-12-25", "")}
	orig := slices.Clone(rows)
	gap := heldSeat("job", 1, "2026-12-23", "2026-12-25")
	d, err := per.PlanSeats([]per.SeatNeed{req}, []per.SeatLimit{seatLimit(1)}, rows)
	if err != nil || !slices.Equal(d.Add, []per.SeatPart{gap}) || !slices.Equal(d.Keep, rows) || len(d.Release) > 0 {
		t.Fatal("提前重复占", d, err)
	}
	// 原计划不动，重查后两片均已占。
	replay, err := per.PlanSeats([]per.SeatNeed{req}, []per.SeatLimit{seatLimit(1)}, slices.Concat(rows, d.Add))
	if err != nil || len(replay.Add) != 0 || len(replay.Keep) != 2 || !slices.Equal(rows, orig) {
		t.Fatal("重试多扣或修改历史", replay, err)
	}
	req.Scope, req.Period.From = req.Period, "2026-12-25"
	d, err = per.PlanSeats([]per.SeatNeed{req}, []per.SeatLimit{seatLimit(1)}, slices.Concat(rows, d.Add))
	if err != nil || len(d.Add) != 0 || !slices.Equal(d.Release, []per.SeatPart{gap}) {
		t.Fatal("推迟退错日期", d, err)
	}
}

// TestPER0032Move 换岗只预留新岗，不提前释放原岗，不借原岗接收他人。
func TestPER0032Move(t *testing.T) {
	req, newLimit := jobNeed(), seatLimit(1)
	req.Quota, newLimit.Quota = "new", "new"
	req.Period.Until = "2026-12-26"
	rows := []per.SeatPart{heldSeat("job", 1, "2026-12-01", "")}
	limits := []per.SeatLimit{seatLimit(1), newLimit}
	d, err := per.PlanSeats([]per.SeatNeed{req}, limits, rows)
	want := heldSeat("job", 1, "2026-12-23", "2026-12-26")
	if err != nil || !slices.Equal(d.Release, []per.SeatPart{want}) || len(d.Add) != 1 || d.Add[0].Quota != "new" {
		t.Fatal("换岗未按交集办理", d, err)
	}
	// 待生效的原岗仍由本人占用。
	other := jobNeed()
	other.Job = "other"
	if d, err = per.PlanSeats([]per.SeatNeed{req, other}, limits, rows); err == nil || len(d.Release)+len(d.Add) > 0 {
		t.Fatal("原岗提前释放", d, err)
	}
}
