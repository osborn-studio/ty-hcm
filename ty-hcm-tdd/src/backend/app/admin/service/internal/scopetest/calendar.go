// 测试数据构造使用显式账套日历，不能依赖运行机器的时区。
package scopetest

import "time"

// BusinessDays 日期列保存业务时区内的年月日，截止瞬间本身不包含在有效区间内。
func BusinessDays(from, until time.Time, loc *time.Location) (time.Time, time.Time) {
	date := func(at time.Time) time.Time {
		y, m, d := at.In(loc).Date()
		return time.Date(y, m, d, 0, 0, 0, 0, time.UTC)
	}
	return date(from), date(until.Add(-time.Nanosecond))
}
