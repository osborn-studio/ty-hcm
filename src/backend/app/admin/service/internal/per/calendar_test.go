// 工作日历与账套时刻按指定时区核准，中午切换不能自行归日。
package per

import (
	"testing"
	"time"

	"go-wind-admin/app/admin/service/internal/orgfacts"
)

// coverageCalendar 测试任职的三种日期依据。
func coverageCalendar() CalendarBasis {
	return CalendarBasis{BusinessZone: "Asia/Shanghai", WorkZone: "America/New_York", BookZone: "Asia/Shanghai",
		Worksite: "store", Calendar: "us-east", Period: orgfacts.Period{From: "2028-02-01"}, Revision: 1, Proof: "approved"}
}

// TestPERCoverageCalendar 不能沿用失效工作日历或未知时区。
func TestPERCoverageCalendar(t *testing.T) {
	c := coverageCalendar()
	a := coverageAssignment()
	if err := CheckCalendar(a, []CalendarBasis{c}); err != nil {
		t.Fatal(err)
	}
	// 逐一去掉已有依据。
	for _, f := range []*string{&c.BusinessZone, &c.WorkZone, &c.BookZone, &c.Worksite, &c.Calendar, &c.Proof} {
		old := *f
		*f = ""
		if CheckCalendar(a, []CalendarBasis{c}) == nil {
			t.Fatal("缺失日历字段被允许")
		}
		*f = old
	}
	c.Period.Until = "2028-04-01"
	if CheckCalendar(a, []CalendarBasis{c}) == nil {
		t.Fatal("日历开放尾段缺失")
	}
}

// TestPERCoverageDayDecision 纽约夏令时转换日按当地午夜计算，不按 24 小时推算。
func TestPERCoverageDayDecision(t *testing.T) {
	c := coverageCalendar()
	c.BookZone = c.WorkZone
	midnight := time.Date(2028, 3, 12, 5, 0, 0, 0, time.UTC)
	got, err := c.BookDay(midnight, DayDecision{})
	if err != nil || got != "2028-03-12" {
		t.Fatal("当地零点错误")
	}
	// 当天跳过一个小时，十一小时后即当地正午。
	noon := midnight.Add(11 * time.Hour)
	if _, err = c.BookDay(noon, DayDecision{}); err == nil {
		t.Fatal("日内切换缺核准仍通过")
	}
	decision := DayDecision{At: noon, From: "2028-03-13", Proof: "day-review"}
	got, err = c.BookDay(noon, decision)
	if err != nil || got != decision.From {
		t.Fatal("独立核准日未采用")
	}
	rejectDistantDay(t, c, noon, decision)
}

// rejectDistantDay 归属日不能超越紧邻的自然日。
func rejectDistantDay(t *testing.T, c CalendarBasis, noon time.Time, decision DayDecision) {
	t.Helper()
	decision.From = "2028-03-14"
	if _, err := c.BookDay(noon, decision); err == nil {
		t.Fatal("超范围日归属被采用")
	}
}

// TestPERCoverageMidnightPrecision 零点后一个纳秒仍然属于日内变更。
func TestPERCoverageMidnightPrecision(t *testing.T) {
	c := coverageCalendar()
	after := time.Date(2028, 2, 1, 16, 0, 0, 1, time.UTC)
	if _, err := c.BookDay(after, DayDecision{}); err == nil {
		t.Fatal("零点后变更被误判为零点")
	}
}
