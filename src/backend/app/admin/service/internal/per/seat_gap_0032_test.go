// 额度核准为零、缺失与来源冲突按不同原因提示。
package per

import (
	"errors"
	"testing"

	"go-wind-admin/app/admin/service/internal/orgfacts"
)

// crossMonthJob 为同一岗位构造跨月切换的两版核准。
func crossMonthJob(first, bound, until string) (SeatNeed, []SeatLimit) {
	job := SeatNeed{Job: "P", Kind: "PRIMARY", Quota: "Q", FTE: "1", Period: orgfacts.Period{From: first, Until: until}}
	a := SeatLimit{Quota: "Q", Version: 1, Limit: 1, Period: orgfacts.Period{From: first, Until: bound}}
	b := SeatLimit{Quota: "Q", Version: 2, Limit: 1, Period: orgfacts.Period{From: bound, Until: until}}
	return job, []SeatLimit{a, b}
}

// TestPER0032ZeroGap 只有唯一核准版明确为零才报编制为零，缺版及多版继续分别拦截。
func TestPER0032ZeroGap(t *testing.T) {
	job, v := crossMonthJob("2026-12-31", "2027-01-01", "2027-01-02")
	v[1].Limit = 0
	d, err := PlanSeats([]SeatNeed{job}, v, nil)
	var gap *SeatGap
	if len(d.Add) != 0 || !errors.As(err, &gap) || gap.Period != v[1].Period || gap.Cause.Error() != "编制为 0" || !errors.Is(err, ErrZeroCapacity) {
		t.Fatal("零编制被误判", gap, err)
	}
	// 明确为零也不能掩盖重叠版本。
	if _, err = PlanSeats([]SeatNeed{job}, v[:1], nil); !errors.Is(err, orgfacts.ErrMissing) {
		t.Fatal("误判缺版", err)
	}
	if _, err = PlanSeats([]SeatNeed{job}, append(v, v[1]), nil); !errors.Is(err, orgfacts.ErrConflict) {
		t.Fatal("误判多版", err)
	}
}

// TestPER0032YearBoundary 年末、普通月末和闰日的交集都要延续原单位，不能多占一天。
func TestPER0032YearBoundary(t *testing.T) {
	for _, days := range [][3]string{
		{"2026-12-30", "2027-01-01", "2027-01-03"},
		{"2027-02-28", "2027-03-01", "2027-03-03"},
		{"2028-02-29", "2028-03-01", "2028-03-02"},
	} {
		job, v := crossMonthJob(days[0], days[1], days[2])
		before := SeatPart{Job: job.Job, Quota: job.Quota, Unit: 1, Period: v[0].Period}
		d, err := PlanSeats([]SeatNeed{job}, v, []SeatPart{before})
		// 新版首日才补后段，旧段只保留不退还。
		if err != nil || len(d.Keep) != 1 || d.Keep[0] != before || len(d.Add) != 1 || d.Add[0].Period != v[1].Period || len(d.Release) != 0 {
			t.Fatal("跨月编制期间错误", days, d, err)
		}
	}
}
