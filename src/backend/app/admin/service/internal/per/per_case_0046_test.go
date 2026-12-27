// 追溯变更以原始任职期间为准，时钟、查看日和今日在册情况不参与计算。
package per

import (
	"errors"
	"reflect"
	"slices"
	"testing"

	"go-wind-admin/app/admin/service/internal/orgfacts"
)

// typeRequest 试用期已满但未转正的劳务工作 23 日变更。
func typeRequest() RelationChange {
	return RelationChange{MattersComplete: true, LockedComplete: true, Application: pendingCase(1, "TYPE", "A"), Work: orgfacts.Period{From: "2026-12-01"},
		Kind: "FULL_TIME", Status: "PROBATION", Trial: orgfacts.Period{From: "2026-12-01", Until: "2026-12-21"}}
}

// relationJob 变更前的免占劳务，使用稳定岗位来源。
func relationJob(job, first, until string) SeatNeed {
	return SeatNeed{Job: job, Kind: "PART_TIME", Quota: "quota-" + job, Period: orgfacts.Period{From: first, Until: until},
		FTE: "0.25", Labor: true, Exempt: true, Reason: "exempt-" + job}
}

// conversionJobs 22 日已结束、23 日最后一天、24 至 25 日及 24 日起持续兼岗。
func conversionJobs() []SeatNeed {
	primary := relationJob("primary", "2026-12-01", "")
	primary.Kind, primary.FTE, primary.Exempt, primary.Reason = "PRIMARY", "1", false, ""
	support := relationJob("support", "2026-12-04", "2026-12-08")
	support.Kind, support.Exempt, support.Reason = "SECONDMENT", false, ""
	return []SeatNeed{primary, relationJob("before", "2026-12-20", "2026-12-23"),
		relationJob("same", "2026-12-20", "2026-12-24"), relationJob("ended", "2026-12-24", "2026-12-26"),
		relationJob("future", "2026-12-24", "2027-01-01"), support}
}

// conversionLimits 每岗只给一个单位。
func conversionLimits(jobs []SeatNeed) []SeatLimit {
	var limits []SeatLimit
	for _, job := range jobs {
		limits = append(limits, SeatLimit{Quota: job.Quota, Period: job.Period, Version: 1, Limit: 1})
	}
	return limits
}

// occupiedRelation 原岗的实占或其他人员预留。
func occupiedRelation(j SeatNeed) SeatPart {
	return SeatPart{Job: j.Job, Quota: j.Quota, Unit: 1, Period: j.Period}
}

// TestPER0046Retro 变更只补实际重叠的兼岗，保留过期试用事实和已占主岗。
func TestPER0046Retro(t *testing.T) {
	q, jobs := typeRequest(), conversionJobs()
	unchanged := slices.Clone(jobs)
	got, err := q.Plan(jobs, conversionLimits(jobs), []SeatPart{occupiedRelation(jobs[0])})
	if err != nil || got.Status != "PROBATION" || got.Trial != q.Trial || !slices.Equal(jobs, unchanged) {
		t.Fatal("重置试用或改动历史", err)
	}
	// 23 日只补一天，24 日以来按原期间；当前已结束仍要补足。
	add := []SeatPart{occupiedRelation(jobs[2]), occupiedRelation(jobs[3]), occupiedRelation(jobs[4])}
	add[0].Period.From = "2026-12-23"
	if !slices.Equal(got.Seats.Add, add) || len(got.Seats.Release) != 0 {
		t.Fatal("追溯期间错误", got.Seats)
	}
	keep := occupiedRelation(jobs[0])
	keep.Period.From = "2026-12-23"
	if !slices.Equal(got.Seats.Keep, []SeatPart{keep}) {
		t.Fatal("已占主岗重复扣减", got.Seats)
	}
}

// TestPER0046Gap 只缺已结束兼岗的一日也必须整单退回。
func TestPER0046Gap(t *testing.T) {
	q, jobs := typeRequest(), conversionJobs()
	busy := occupiedRelation(jobs[3])
	busy.Job, busy.Period.From = "other", "2026-12-25"
	got, err := q.Plan(jobs, conversionLimits(jobs), []SeatPart{busy})
	var gap *SeatGap
	if !errors.As(err, &gap) || gap.Period != busy.Period || !reflect.DeepEqual(got, RelationPlan{}) {
		t.Fatal("不足后残留部分差额", got, err)
	}
}

// TestPER0046Trial 正式不重设，试用中和已满未转正均保留原起止。
func TestPER0046Trial(t *testing.T) {
	q, jobs := typeRequest(), conversionJobs()[:1]
	for _, status := range []string{"PROBATION", "REGULAR"} {
		q.Status = status
		q.Trial.Until = "2027-01-01"
		if status == "REGULAR" {
			q.Trial = orgfacts.Period{}
		}
		got, err := q.Plan(jobs, conversionLimits(jobs), nil)
		if err != nil || got.Status != status || got.Trial != q.Trial {
			t.Fatal("改变试用事实", got, err)
		}
	}
}

// TestPER0046Exemption 占转占、占转免、免转占、免转免均只改生效期。
func TestPER0046Exemption(t *testing.T) {
	q, jobs := typeRequest(), conversionJobs()[:1]
	q.Kind = "LABOR"
	for _, old := range []bool{false, true} {
		for _, next := range []bool{false, true} {
			q.Exemptions = nil
			if next {
				q.Exemptions = map[string]string{"primary": "approved"}
			}
			checkConversion(t, q, jobs, old)
		}
	}
}

// checkConversion 变更后只允许原岗在 23 日之后产生一类差额。
func checkConversion(t *testing.T, q RelationChange, jobs []SeatNeed, old bool) {
	t.Helper()
	var occupied []SeatPart
	jobs[0].Exempt, jobs[0].Reason = old, ""
	if old {
		jobs[0].Reason = "former"
	} else {
		occupied = []SeatPart{occupiedRelation(jobs[0])}
	}
	plan, err := q.Plan(jobs, conversionLimits(jobs), occupied)
	// 预期仅限变更日后的占用。
	affected := occupiedRelation(jobs[0])
	affected.Period.From = q.Application.Period.From
	expected := conversionDelta(affected, old, q.Exemptions == nil)
	if err != nil || !reflect.DeepEqual(plan.Seats, expected) {
		t.Fatal("占免差额不符", plan.Seats, expected, err)
	}
}

// conversionDelta 免转免无扣退，其他三种变化分别检查。
func conversionDelta(affected SeatPart, old, required bool) SeatDelta {
	var expected SeatDelta
	switch {
	case old && required:
		expected.Add = []SeatPart{affected}
	case !old && required:
		expected.Keep = []SeatPart{affected}
	case !old:
		expected.Release = []SeatPart{affected}
	}
	return expected
}

// TestPER0046Invalid 身份、试用状态和免占范围不明时不推测。
func TestPER0046Invalid(t *testing.T) {
	jobs := conversionJobs()[:1]
	for _, change := range []func(*RelationChange){
		func(q *RelationChange) { q.Kind = "UNKNOWN" }, func(q *RelationChange) { q.Application.Kind = "PAY" },
		func(q *RelationChange) { q.Status = "" }, func(q *RelationChange) { q.Trial.Until = "" },
		func(q *RelationChange) { q.Exemptions = map[string]string{"primary": "ref"} },
		func(q *RelationChange) { q.Kind = "LABOR"; q.Exemptions = map[string]string{"primary": " "} },
		func(q *RelationChange) { q.Kind = "LABOR"; q.Exemptions = map[string]string{"missing": "ref"} },
	} {
		// 各种错误单独提交。
		q := typeRequest()
		change(&q)
		if _, err := q.Plan(jobs, conversionLimits(jobs), nil); err == nil {
			t.Errorf("错误受理 %v", q)
		}
	}
}

// TestPER0046Incomplete 不得把未查锁期或在办单的零值当作通过。
func TestPER0046Incomplete(t *testing.T) {
	full, jobs := typeRequest(), conversionJobs()
	q := RelationChange{Application: full.Application, Work: full.Work, Kind: full.Kind, Status: full.Status, Trial: full.Trial}
	if _, err := q.Plan(jobs, conversionLimits(jobs), nil); !errors.Is(err, orgfacts.ErrMissing) {
		t.Fatal("缺在办和锁期", err)
	}
}

// TestPER0046Empty 即使传来部分有效记录，缺完整性标志仍然拒绝。
func TestPER0046Empty(t *testing.T) {
	q, jobs := typeRequest(), conversionJobs()
	if _, err := q.Plan(jobs, conversionLimits(jobs), nil); err != nil {
		t.Fatal(err)
	}
	for _, matters := range []bool{true, false} {
		q.MattersComplete, q.LockedComplete = matters, !matters
		q.Locked = []orgfacts.Period{{From: "2026-02-01", Until: "2026-02-02"}}
		if _, err := q.Plan(jobs, conversionLimits(jobs), nil); !errors.Is(err, orgfacts.ErrMissing) {
			t.Fatal(matters, err)
		}
	}
}
