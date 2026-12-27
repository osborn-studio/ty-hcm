// 按冻结类别区分最后工作日和额外任职的含末日，未接入的业务不能借用其他期间。
package directory

import (
	"testing"
	"time"

	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/perstore"
)

// TestPER0017PeriodBounds 支援、兼岗仍含最后一天，离职回看末日且沿用原雇佣上界。
func TestPER0017PeriodBounds(t *testing.T) {
	day := time.Date(2028, 3, 1, 0, 0, 0, 0, time.UTC)
	for _, axis := range []string{"SECONDMENT", "PART_TIME"} {
		t.Run(axis, func(t *testing.T) {
			w := perstore.ExecutionPeriods{Business: "MOVE", From: day}
			p := &perstore.TermProof{Axis: axis, Day: "2028-03-01", Last: "2028-03-03"}
			if err := executionDates(&w, p, nil); err != nil || !w.From.Equal(day) || w.Until == nil || !w.Until.Equal(day.AddDate(0, 0, 3)) {
				t.Fatal("额外任职没有覆盖首尾两日", err)
			}
		})
	}
	// 闰日是最后工作日，原雇佣排他止日不再顺延。
	until := day.AddDate(0, 1, 0)
	w := perstore.ExecutionPeriods{Business: "EXIT", From: day}
	p := &perstore.TermProof{Axis: "EXIT", Day: "2028-03-01", Last: "2028-02-29"}
	v := &termChange{job: &ent.HcmPerEmployment{ValidFrom: day.AddDate(-1, 0, 0), ValidUntil: &until}}
	if err := executionDates(&w, p, v); err != nil || !w.From.Equal(day.AddDate(0, 0, -1)) || w.Until == nil || !w.Until.Equal(until) {
		t.Fatal("离职期间没有按原雇佣界限核查", err)
	}
}

// TestPER0017RejectPeriod 未知类别、错配、离职缺原始雇佣和日期不一致均拒绝。
func TestPER0017RejectPeriod(t *testing.T) {
	day := time.Date(2028, 3, 1, 0, 0, 0, 0, time.UTC)
	v := &termChange{job: &ent.HcmPerEmployment{ValidFrom: day.AddDate(-1, 0, 0)}}
	for _, tc := range []struct {
		business, axis, last string      // 冻结业务、属性及最后一天。
		term                 *termChange // 锁内复核的雇佣。
	}{
		{"AMEND", "EXIT", "2028-02-29", v}, {"UNKNOWN", "SECONDMENT", "2028-03-05", v},
		{"MOVE", "UNKNOWN", "2028-03-05", v}, {"MOVE", "EXIT", "2028-02-29", v},
		{"EXIT", "EXIT", "2028-02-29", nil}, {"EXIT", "EXIT", "2028-02-28", v},
		{"EXIT", "EXIT", "", v}, {"MOVE", "SECONDMENT", "2028-02-29", v},
	} {
		// 未知类别不得走额外任职的算法。
		w := perstore.ExecutionPeriods{Business: tc.business, From: day}
		p := &perstore.TermProof{Axis: tc.axis, Day: "2028-03-01", Last: tc.last}
		if err := executionDates(&w, p, tc.term); err != ErrConflict {
			t.Errorf("错误期间未拒绝 %s %s %s", tc.business, tc.axis, tc.last)
		}
	}
}
