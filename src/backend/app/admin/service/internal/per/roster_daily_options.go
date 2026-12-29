// 名册筛选在权限投影后、归并代表公司前取值。
package per

// DailyFilters 无法用于全页签筛选的列不提供选项。
func (q DailyQuery) DailyFilters(rows []DailyWork) map[string]map[string]bool {
	out := map[string]map[string]bool{}
	for _, k := range []string{"company", "store", "department", "position", "status"} {
		out[k] = map[string]bool{}
	}
	// 任何一条工作缺列都不能使用该筛选。
	for _, w := range rows {
		state := w.state(q.Day)
		if state == "" || !q.accepts(state) {
			continue
		}
		// 待入职尚未确定的正式资料不能用于过滤。
		fields := w.forTab(state).Fields
		for k, set := range out {
			if v, ok := fields[k]; !ok {
				delete(out, k)
			} else if v != "" {
				set[v] = true
			}
		}
	}
	return out
}
