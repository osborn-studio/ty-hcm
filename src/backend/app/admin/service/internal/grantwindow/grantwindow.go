// Package grantwindow 求直授、身份、组织和事项等各授权来源有效期的交集。
// 本包只做纯计算，不接数据库；各来源是否适用、拒绝是否优先由调用方先行保证。
package grantwindow

import "time"

// Span 是一段授权有效期，左闭右开，起点和终点都是 UTC 绝对时刻。
type Span struct {
	From      time.Time  // 生效起点，含。
	Until     time.Time  // 生效终点，不含。
	RevokedAt *time.Time // 撤回时刻，可选；不晚于起点表示预约已撤回，没有任何有效时段。
}

// Bounds 返回各来源授权时段的交集：起点取最晚、终点取最早，结果的撤回时刻为空。
// 没有来源、任一段无效或已撤回、交集为空（含首尾相接）时返回零值与 false。
// 本函数不修改入参的切片和指针。
func Bounds(parts []Span) (Span, bool) {
	// 没有任何来源就没有授权时段。
	if len(parts) == 0 {
		return Span{}, false
	}
	// 以第一段的实际有效期作为交集的初值。
	window, ok := parts[0].effective()
	if !ok {
		return Span{}, false
	}
	// 其余各段逐个收紧交集，任一段没有有效时段即整体为空。
	for _, part := range parts[1:] {
		span, ok := part.effective()
		if !ok {
			return Span{}, false
		}
		window = window.narrow(span)
	}
	return window.settled()
}

// Active 判定时刻 at 是否落在各来源授权时段的交集内：命中时返回该交集，否则返回零值与 false。
// 交集为空或 at 为零值时都不命中；本函数不修改入参的切片和指针。
func Active(at time.Time, parts []Span) (Span, bool) {
	// 零值时刻不是有效的时间点。
	if at.IsZero() {
		return Span{}, false
	}
	// 先求出各来源的交集。
	window, ok := Bounds(parts)
	// 左闭右开：起点当刻命中，终点当刻不命中。
	if !ok || at.Before(window.From) || !at.Before(window.Until) {
		return Span{}, false
	}
	return window, true
}

// effective 返回本段的实际有效期；起点或终点缺失、倒序、预约已撤回时没有有效时段。
func (s Span) effective() (Span, bool) {
	// 起点和终点必填，终点须严格晚于起点。
	if s.From.IsZero() || s.Until.IsZero() || !s.From.Before(s.Until) {
		return Span{}, false
	}
	// 未撤回的时段按原截止时间生效。
	if s.RevokedAt == nil {
		return Span{From: s.From, Until: s.Until}, true
	}
	// 撤回时刻不晚于起点表示预约已撤回，没有任何有效时段。
	if !s.RevokedAt.After(s.From) {
		return Span{}, false
	}
	// 否则撤回时刻早于截止时，以撤回时刻为终点。
	return Span{From: s.From, Until: earlier(s.Until, *s.RevokedAt)}, true
}

// narrow 用另一段收紧交集：起点取较晚者，终点取较早者，是否为空留到最后判定。
func (s Span) narrow(other Span) Span {
	return Span{From: later(s.From, other.From), Until: earlier(s.Until, other.Until)}
}

// settled 规范交集的表示：以 UTC 返回，起点不早于终点时交集为空。
func (s Span) settled() (Span, bool) {
	// 首尾相接也不算有效交集。
	if !s.From.Before(s.Until) {
		return Span{}, false
	}
	return Span{From: s.From.UTC(), Until: s.Until.UTC()}, true
}

// earlier 返回两个瞬时中较早的一个。
func earlier(a, b time.Time) time.Time {
	if b.Before(a) {
		return b
	}
	return a
}

// later 返回两个瞬时中较晚的一个。
func later(a, b time.Time) time.Time {
	if a.Before(b) {
		return b
	}
	return a
}
