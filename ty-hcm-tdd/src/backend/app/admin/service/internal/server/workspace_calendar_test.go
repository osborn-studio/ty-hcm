package server_test

import (
	"testing"
	"time"
)

// TestWorkspaceCutoverCalendar 同一时刻上海与旧金山可能分属不同业务日。
func TestWorkspaceCutoverCalendar(t *testing.T) {
	at := time.Date(2026, time.December, 19, 16, 0, 0, 0, time.UTC)
	if accessFixtureDay(t, at, "Asia/Shanghai") != "2026-12-20" || accessFixtureDay(t, at, "America/Los_Angeles") != "2026-12-19" {
		t.Fatal("合成访问表单须按账套时区解释日历")
	}
	if accessFixtureDay(t, at.Add(-time.Nanosecond), "Asia/Shanghai") != "2026-12-19" {
		t.Fatal("提前跨越账套零点")
	}
}
