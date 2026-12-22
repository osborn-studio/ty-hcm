// 按固定偏移的时区段求业务日，跨到前一日的回拨可能使同一天分成多段。
package orgclock

import "time"

// dayInterval 保留最初进入和最后退出的时刻，断续日期不能直接按整段入账。
type dayInterval struct {
	from  time.Time // 最早进入该日的 UTC 时刻，含。
	until time.Time // 最后离开该日的 UTC 时刻，不含。
	split bool      // 两段之间出现了其他业务日。
}

// interval 从后往前检查各时区段，覆盖所有 IANA 时区相对 UTC 的日历偏移。
func (c civil) interval(loc *time.Location) (dayInterval, error) {
	// 当地日的前后各留一天，只用作搜索边界，不假定业务日长 24 小时。
	lower := time.Time(c).Add(-24 * time.Hour)
	var result dayInterval
	for end := time.Time(c).Add(48 * time.Hour); end.After(lower); {
		// 从右端点前一纳秒找到本段，未指定起点表示区段向前无限延伸。
		last := end.Add(-time.Nanosecond).In(loc)
		start, _ := last.ZoneBounds()
		if start.IsZero() || start.Before(lower) {
			start = lower
		}
		result.include(c.midnight(last), start.UTC(), end)
		end = start.UTC()
	}
	// 完全没有交集表示当地日整体跳过。
	if !result.from.Before(result.until) {
		return dayInterval{}, ErrDay
	}
	return result, nil
}

// include 在本段偏移下按两次公历零点裁剪，只有实际相交的部分属于该日。
func (r *dayInterval) include(midnight, left, right time.Time) {
	// 在固定偏移内，两次公历零点的时差为整 24 小时。
	if next := midnight.Add(24 * time.Hour); next.Before(right) {
		right = next
	}
	if midnight.After(left) {
		left = midnight
	}
	if !left.Before(right) {
		return
	}
	// 首次命中的是最晚一段，相邻片段可合并，留有间隙则标记日期不连续。
	if !r.from.Before(r.until) {
		r.until = right
	} else if !right.Equal(r.from) {
		r.split = true
	}
	r.from = left
}
