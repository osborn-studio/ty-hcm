// 管理员交接缺口的判定入口，只做纯计算。
package continuity

import "time"

// FirstGap 返回从 at 起第一处无人管理缺口的时刻，以及此后是否存在缺口。
// 传入窗口须已启用且资格核实，本函数只按企业及完整范围精确筛选，不修改输入。
func FirstGap(scope Scope, at time.Time, windows []Window) (time.Time, bool) {
	// 非法范围没有任何可用覆盖，查询时刻即为缺口。
	if !valid(scope) {
		return at, true
	}
	// 游标从查询时刻起算。
	cursor := at
	// 按合并后的连续覆盖逐段向后推进。
	for _, part := range merge(collect(scope, at, windows)) {
		// 段起点晚于游标说明游标处无人管理。
		if part.start.After(cursor) {
			break
		}
		// 无期限的覆盖之后不会再有缺口。
		if part.unbounded {
			return time.Time{}, false
		}
		// 游标推进到本段终点。
		cursor = part.end
	}
	return cursor, true
}
