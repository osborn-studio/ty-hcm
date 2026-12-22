// 同一日期内的重复零点与跨日回拨必须分开验证。
package orgclock

import (
	"testing"
	"time"
)

// 圣约翰斯当地 00:01 回拨至前一日 23:01，当日首分钟仍属十一月一日。
func TestStartDiscontinuousDay(t *testing.T) {
	const zone = "America/St_Johns"
	first := time.Date(2009, 11, 1, 2, 30, 0, 0, time.UTC)
	// 验证两次进入同一日的时刻以及夹在其中的前一日。
	for _, sample := range []dayCase{
		{first.Add(-time.Nanosecond), zone, "2009-10-31"},
		{first, zone, "2009-11-01"},
		{first.Add(time.Minute), zone, "2009-10-31"},
		{first.Add(time.Hour), zone, "2009-11-01"},
	} {
		sample.run(t)
	}
	// 日历起点必须是首次进入，不得忽略最早一分钟。
	startCase{"2009-11-01", zone, first}.run(t)
}

// 单一半开区间不能无损表达两段日期，不得截断日期或计入相邻日期。
func TestWindowRejectsDiscontinuousDays(t *testing.T) {
	// 两个相邻业务日都分成两段，对两边都应明确拒绝。
	for _, day := range []string{"2009-10-31", "2009-11-01"} {
		got, err := Window(day, "America/St_Johns", "UTC")
		if err == nil || got != (Period{}) {
			t.Errorf("当地日 %s 并不连续，不应给出单区间 %+v，错误 %v", day, got, err)
		}
	}
}

// 亚速尔群岛从 01:00 回拨至当日 00:00，两个零点同属一个连续的 25 小时日。
func TestStartRepeatedMidnight(t *testing.T) {
	const day, zone = "2026-10-25", "Atlantic/Azores"
	first := time.Date(2026, 10, 25, 0, 0, 0, 0, time.UTC)
	// 同一当地零点在 UTC 时间轴上出现两次。
	for _, at := range []time.Time{first, first.Add(time.Hour)} {
		if local := inZone(t, at, zone).Format(time.DateTime); local != day+" 00:00:00" {
			t.Fatalf("期望当地零点，实际为 %s", local)
		}
	}
	// 起点和期间均包括第一次零点，两个零点之间无日期变化。
	startCase{day, zone, first}.run(t)
	p, err := Window(day, zone, zone)
	if err != nil || !p.From.Equal(first) || !p.Until.Equal(first.Add(25*time.Hour)) || p.BookFrom != day || p.BookTo != day {
		t.Fatalf("期望连续 25 小时且账套日期不变，实际为 %+v，错误 %v", p, err)
	}
}
