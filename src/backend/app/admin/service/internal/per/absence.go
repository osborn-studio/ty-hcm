// 未到确认的最低依据由现场核实与原单关闭共用。
package per

// AbsenceConfirmed 须有明确未到结论和有效原因，不能把缺席资料视为本人未到。
func AbsenceConfirmed(state, reason string) bool {
	_, ok := ProfileText(reason, 500)
	return state == "ABSENT" && ok
}
