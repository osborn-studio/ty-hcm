// 管理时段区间运算：按拒绝边界切段，并移除所有命中显式拒绝的部分。
package adminscope

import (
	"slices"
	"time"
)

// exclude 从允许区间中切除全部拒绝段，保留前后及拒绝之间的有效部分。
func exclude(p period, blocks []period) []period {
	points := cutBoundaries(p, blocks)
	parts := make([]period, 0, len(points))
	// 逐段核对起点是否落在任一拒绝区间内。
	for i := 1; i < len(points); i++ {
		part := period{start: points[i-1], end: points[i]}
		if !blocked(part.start, blocks) {
			parts = append(parts, part)
		}
	}
	return coalesced(parts)
}

// cutBoundaries 收集原区间及所有内部拒绝边界并排序去重。
func cutBoundaries(p period, blocks []period) []time.Time {
	points := []time.Time{p.start, p.end}
	// 拒绝段两端都可能成为允许覆盖的新端点。
	for _, block := range blocks {
		points = appendBoundary(points, p, block.start)
		points = appendBoundary(points, p, block.end)
	}
	slices.SortFunc(points, func(a, b time.Time) int { return a.Compare(b) })
	return slices.CompactFunc(points, func(a, b time.Time) bool { return a.Equal(b) })
}

// blocked 判断时刻是否命中任一含起不含终的拒绝区间。
func blocked(at time.Time, blocks []period) bool {
	// 任一适用拒绝都优先于允许。
	for _, block := range blocks {
		if !at.Before(block.start) && at.Before(block.end) {
			return true
		}
	}
	return false
}
