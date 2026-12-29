// 同一人多份工作只从当前筛选实际命中的工作选择。
package directory

import (
	"go-wind-admin/app/admin/service/internal/per"
	"testing"
)

// TestPERPage0003Switch 两边获权才允许切换，第三家已不在当前筛选中。
func TestPERPage0003Switch(t *testing.T) {
	a, b, c := rosterSample(1, 1, "甲", "0001"), rosterSample(2, 2, "乙", "0002"), rosterSample(3, 3, "丙", "0003")
	r := dailyRead{basis: rosterBasis(a, b, c), rows: map[string]DailyAssignment{}}
	for _, w := range []per.DailyWork{a, b, c} {
		row := DailyAssignment{Work: w}
		row.Request.State = "ACTIVE"
		r.rows[dailyIdentity(w)] = row
	}
	// 仅两家仍在当前筛选内。
	line := per.DailyLine{Work: a, Multiple: true}
	r.active = map[string]per.DailyWork{a.Segment: a, b.Segment: b}
	if got := r.companyWorks(line); len(got) != 2 || got[1].CompanyID != b.CompanyID {
		t.Fatal("切换范围错误")
	}
	delete(r.active, b.Segment)
	if len(r.companyWorks(line)) != 1 {
		t.Fatal("撤权仍能切换")
	}
}
