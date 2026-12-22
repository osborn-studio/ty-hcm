// 管理授权的测试数据覆盖上海当天凌晨有效的业务日。
package scopetest

import (
	"testing"
	"time"
)

// TestBookCalendar 以 UTC 表示输入时，午夜截止与午夜过后应落在不同末日。
func TestBookCalendar(t *testing.T) {
	loc, err := time.LoadLocation("Asia/Shanghai")
	if err != nil {
		t.Fatal(err)
	}
	from := time.Date(2026, 12, 18, 18, 0, 0, 0, time.UTC)
	midnight := time.Date(2026, 12, 20, 16, 0, 0, 0, time.UTC)
	start, end := BusinessDays(from, midnight, loc)
	if start.Format(time.DateOnly) != "2026-12-19" || end.Format(time.DateOnly) != "2026-12-20" {
		t.Fatal("零点不属于前一时段")
	}
	_, end = BusinessDays(from, midnight.Add(time.Microsecond), loc)
	if !end.Equal(time.Date(2026, 12, 21, 0, 0, 0, 0, time.UTC)) {
		t.Fatal("上海凌晨失去管理覆盖")
	}
}
