// 报到事实、亲验和本次受阻结果各自保留，锁期解除不能直接推进原执行。
package service

// AfterReport 只接收已经提交的报到事实。原单在审先处理关联申请。
func (d ArrivalDates) AfterReport(v ArrivalCase, g ArrivalGrant) ArrivalDateResult {
	if step := d.reportStep(v, g); step != "" {
		return ArrivalDateResult{Action: step}
	}
	result := d.assess(v)
	if result.Action != "REVIEW" {
		return result
	}
	// 解除受阻后先回待到岗，旧尝试不能自动取得新一次的提交资格。
	a := v.Inspection
	if v.Execution == "BLOCKED" || !a.Current || a.By != g.Actor.Stamp() {
		return ArrivalDateResult{Action: "REINSPECT"}
	}
	q := ArrivalRequest{Key: d.Key, Expected: d.Expected, Actual: d.Day, Inspection: a.ID}
	if v.Confirm(g, q) != "CHANGE_DATE" {
		return ArrivalDateResult{Action: "DENY"}
	}
	return result
}

// reportStep 经办人仅可登记消息来源，有到岗权的人按实到记录核定日期。
func (d ArrivalDates) reportStep(v ArrivalCase, g ArrivalGrant) string {
	if !v.permits(g) || v.Key != d.Key || v.Version != d.Expected {
		return "DENY"
	}
	if v.unresolved() && g.Actor.Arrival {
		return "CHECK_RESULTS"
	}
	// 消息本身不能证明员工已到或未到。
	f := v.Fact
	if v.Approved && f.State == "MESSAGE" && f.Source > 0 && d.Day == "" && g.mayVerifySource() {
		return "VERIFY_SOURCE"
	}
	if !v.Approved || !g.Actor.Arrival || d.Day != f.Actual || !v.verifiedVisit() || d.Day == d.Key.Day {
		return "DENY"
	}
	return v.actualDateStep(g)
}

// actualDateStep 已有结果只回查，重新按实到发起前核实当前证件可见范围。
func (v ArrivalCase) actualDateStep(g ArrivalGrant) string {
	if v.Change == "NONE" && v.Execution == "READY" && !g.Actor.Original {
		return "DENY"
	}
	// 已批准的改期只能按原授权回查，不可再受理一份。
	return v.pendingDateStep()
}

// mayVerifySource 报到人和具备入职办理权的人事均可核实消息来源。
func (g ArrivalGrant) mayVerifySource() bool {
	return g.Actor.Arrival || g.Role == "HR" && g.Actor.Handle
}

// unresolved 两步任一不明时均应先按指令核清。
func (v ArrivalCase) unresolved() bool {
	return v.Execution == "UNKNOWN" || v.Execution == "CHECKING" || v.Change == "UNKNOWN" || v.Change == "CHECKING"
}

// pendingDateStep 已受阻的原单只重查被锁日期，不直接重报或更换原批准。
func (v ArrivalCase) pendingDateStep() string {
	switch v.Change {
	case "APPROVING":
		return "RETURN_FIRST"
	case "APPROVED":
		return "CHECK_RESULTS"
	case "NONE":
	default:
		return "DENY"
	}
	// 已有有效确认时不能再从查验入口改期。
	if v.Saved != nil {
		return "DENY"
	}
	if v.Execution == "READY" && v.Review.Stage == "ARRIVAL" || v.Execution == "BLOCKED" && v.Review.Stage == "DATE_BLOCKED" {
		return ""
	}
	return "DENY"
}
