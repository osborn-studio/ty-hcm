// 同单位按占用变化日切片，换岗、改期及追溯重算只返回真实差额。
package perstore

import (
	"slices"
	"testing"

	"go-wind-admin/app/admin/service/internal/per"
)

// heldSeat 既有有效预留或实占，由仓储批量还原。
func heldSeat(job string, n int32, from, until string) per.SeatPart {
	return per.SeatPart{Job: job, Quota: "q", Unit: n, Period: seatSpan(from, until)}
}

// TestPER0032Fragment 有贯穿单位优先沿用，没有时才分片。
func TestPER0032Fragment(t *testing.T) {
	rows := []per.SeatPart{heldSeat("A", 1, "2026-12-23", "2026-12-25"), heldSeat("B", 2, "2026-12-25", "")}
	req := jobNeed()
	d, err := per.PlanSeats([]per.SeatNeed{req}, []per.SeatLimit{seatLimit(2)}, rows)
	want := []per.SeatPart{heldSeat("job", 2, "2026-12-23", "2026-12-25"), heldSeat("job", 1, "2026-12-25", "")}
	if err != nil || !slices.Equal(d.Add, want) {
		t.Fatal("未按变更日换单位", d, err)
	}
	// 贯穿时不挪动编号。
	d, err = per.PlanSeats([]per.SeatNeed{req}, []per.SeatLimit{seatLimit(3)}, rows)
	if err != nil || len(d.Add) != 1 || d.Add[0].Unit != 3 || d.Add[0].Period != req.Period {
		t.Fatal("未优先选贯穿单位", d, err)
	}
}

// TestPER0032Future 高位不能随减编挪号，后段预留不得忽略，缺一天整单失败。
func TestPER0032Future(t *testing.T) {
	req := jobNeed()
	early, late := seatLimit(2), seatLimit(1)
	early.Period.Until, late.Period.From = "2026-12-25", "2026-12-25"
	for _, unit := range []int32{1, 2} {
		rows := []per.SeatPart{heldSeat("other", unit, "2026-12-26", "2026-12-27")}
		d, err := per.PlanSeats([]per.SeatNeed{req}, []per.SeatLimit{early, late}, rows)
		if err == nil || len(d.Add) != 0 {
			t.Fatal("跳过后续预留或挪用高位", d, err)
		}
	}
	// 核准量上升到两位，后段仅第一位仍空闲。
	late.Limit = 2
	rows := []per.SeatPart{heldSeat("other", 2, "2026-12-26", "2026-12-27")}
	d, err := per.PlanSeats([]per.SeatNeed{req}, []per.SeatLimit{early, late}, rows)
	if err != nil || len(d.Add) != 2 || d.Add[1].Unit != 1 {
		t.Fatal("容量换点没有保留", d, err)
	}
}

// TestPER0032Last 并列岗位争最后一份不得各自占同一单位。
func TestPER0032Last(t *testing.T) {
	primary, part := jobNeed(), jobNeed()
	part.Job, part.Kind = "other", "PART_TIME"
	needs := []per.SeatNeed{primary, part}
	if d, err := per.PlanSeats(needs, []per.SeatLimit{seatLimit(1)}, nil); err == nil || len(d.Add) != 0 {
		t.Fatal("部分占用", d, err)
	}
	d, err := per.PlanSeats(needs, []per.SeatLimit{seatLimit(2)}, nil)
	if err != nil || len(d.Add) != 2 || d.Add[0].Unit == d.Add[1].Unit {
		t.Fatal("两岗未分别占用", d, err)
	}
	// 同一工作不能按相交的两份批准重复占编。
	if _, err = per.PlanSeats([]per.SeatNeed{part, part}, []per.SeatLimit{seatLimit(2)}, nil); err == nil {
		t.Fatal("同岗重复占用")
	}
}

// TestPER0032Gap 精确报告首次缺额的日期，不允许重排高位或吃掉预留。
func TestPER0032Gap(t *testing.T) {
	req := jobNeed()
	for _, unit := range []int32{2, 3} {
		rows := []per.SeatPart{heldSeat("other", unit, "2026-12-26", "2026-12-27")}
		if unit == 2 {
			rows = append(rows, heldSeat("next", 1, "2026-12-26", "2026-12-27"))
		}
		d, err := per.PlanSeats([]per.SeatNeed{req}, []per.SeatLimit{seatLimit(2)}, rows)
		gap, ok := err.(*per.SeatGap)
		if !ok || gap.Period != rows[0].Period || gap.Quota != "q" || len(d.Add) != 0 {
			t.Fatal("缺额定位错误", d, err)
		}
	}
}
