// 对照入职 6.6 逐状态给出门店页签、等候角色和可能办理的动作。
package per

// filler 代录人和审批代理是两种不同的归属。
func (q DeskCase) filler() string {
	if !q.ByHR {
		return "员工本人"
	}
	switch q.Response {
	case "CONFIRMED":
		return "HR 代录，本人已确认"
	case "WITNESSED":
		return "HR 代录，已当面核对"
	case "DISPUTED", "CORRECTED", "UPHELD":
		return "HR 代录，本人说有误"
	default:
		return "HR 代录，本人未确认"
	}
}

// entryProgress 已批改期未落实不能记为入职失败。
func (q DeskCase) entryProgress() DeskProgress {
	switch q.Stage {
	case "DRAFT":
		return q.transferStep(deskStep("待发起", "经办 HR", "继续填写", "EDIT", "DELETE"))
	case "FILL", "SUPPLEMENT":
		return q.transferStep(q.fillStep())
	case "VERIFY", "RETURNED", "WITHDRAWN":
		return q.transferStep(q.verifyStep())
	// 未落实的日期改动结束后沿原单待到岗处理。
	case "ARRIVAL_PLAN":
		return q.planStep()
	case "ARRIVAL", "ARRIVAL_LOCKED", "DATE_RETURNED", "DATE_WITHDRAWN", "DATE_STOPPED":
		return q.arrivalStep()
	case "DATE_PENDING", "DATE_FAILED":
		return q.dateStep()
	default:
		return q.entryResult()
	}
}

// fillStep 代录后不再等待员工填写或补交。
func (q DeskCase) fillStep() DeskProgress {
	p := deskStep("待填写", "员工本人", "填写资料", "EDIT_JOB", "BY_HR", "CANCEL")
	p.Tab = "等员工"
	if q.Stage == "SUPPLEMENT" {
		p.Label, p.Next, p.Actions = "待补交", "补交或确认", []string{"BY_HR", "CANCEL"}
	}
	// 代录期间员工没有填写权。
	if q.ByHR {
		p.Tab, p.Waiting, p.Next = "等 HR 核验", "经办 HR", "完成代录"
		p.Actions = []string{"ENTER", "CANCEL"}
		if q.Stage == "FILL" {
			p.Actions = append(p.Actions, "EDIT_JOB", "BY_SELF")
		}
	}
	return p
}

// verifyStep 审批退回单独列示，撤回则回核验。有同名者先核实。
func (q DeskCase) verifyStep() DeskProgress {
	p := deskStep("待核验", "经办 HR", "核验资料", "VERIFY", "RETURN_FIELDS", "EDIT_JOB", "SUBMIT", "CANCEL")
	p.Tab = "等 HR 核验"
	if q.Stage == "RETURNED" {
		p.Label, p.Next = "审批退回", "修改或请本人补交"
		p.Actions = []string{"EDIT_JOB", "RETURN_FIELDS", "CANCEL"}
	} else if q.NameReview {
		p.Waiting, p.Next, p.Actions = "另一位 HR", "核对同名员工", []string{"REVIEW_NAME", "VERIFY", "RETURN_FIELDS", "CANCEL"}
	}
	// 代录有误时必须先核实，不能带着异议送审。
	if q.ByHR {
		p.Actions = append(p.Actions, "EDIT_PROXY")
		switch q.Response {
		case "CORRECTED", "UPHELD":
			p.Next, p.Actions = "等本人重新确认", []string{"EDIT_PROXY", "CANCEL"}
		case "DISPUTED":
			p.Next, p.Actions = "先核实代录内容", []string{"EDIT_PROXY", "CANCEL"}
		}
	}
	return p
}

// arrivalStep 报到后不能按未入职处理，也不能只改计划日期。
func (q DeskCase) arrivalStep() DeskProgress {
	p := deskStep("待到岗", "到岗确认人", "查验到岗", "MISMATCH", "ARRIVED", "ACTUAL_DATE")
	if q.Stage == "ARRIVAL_LOCKED" {
		p.Label, p.Waiting, p.Next = "已报到，实际日期受阻", "获权 HR、独立入职处置人", "核实报到与锁定情况"
		p.Actions = []string{"VERIFY_DATE", "TERMINATE"}
		return p
	}
	if q.ByHR && q.Response == "DISPUTED" {
		p.Next, p.Actions = "核实资料对不上", []string{"MISMATCH"}
	}

	return q.reportStep(p)
}

// reportStep 确有到店事实后，不得用未入职释放发号数量。
func (q DeskCase) reportStep(p DeskProgress) DeskProgress {
	if q.Reported {
		p.Label = "待到岗，已报到"
	} else {
		p.Actions = append(p.Actions, "NO_SHOW", "CHANGE_PLAN")
	}
	// 原经办失效不剥夺独立查验人的权利。
	if q.Transfer {
		p.Actions = append(p.Actions, "TAKE_OVER")
	}
	return p
}

// dateStep 改期受阻仍在改期流程内，不得错误终止原入职。
func (q DeskCase) dateStep() DeskProgress {
	p := deskStep("改期办理中", "系统", "核查改期结果", "QUERY_DATE")
	if q.Stage == "DATE_FAILED" {
		p = deskStep("改期受阻", "独立处置人", "核实后继续或终止改期", "CONTINUE_DATE", "END_DATE")
	}
	p.Tab = "审批中"
	return p
}

// entryResult 终态只查或新开，不能在旧单上重走流程。
func (q DeskCase) entryResult() DeskProgress {
	switch q.Stage {
	case "FAILED":
		p := deskStep("没办成", "独立处置人", "核实后继续或终止", "CONTINUE", "TERMINATE")
		p.Tab = "待到岗"
		return p
	case "APPLIED":
		return deskStep("已入职", "没有", "查看", "VIEW")
	case "CANCELLED":
		return deskStep("已取消", "没有", "查看或重新填写", "VIEW", "REFILL")
	default:
		return DeskProgress{}
	}
}

// planStep 仅变更计划时不允许填写实际查验日期，来过之后须另行查验。
func (q DeskCase) planStep() DeskProgress {
	if q.Reported {
		return q.arrivalStep()
	}
	p := deskStep("待到岗，员工还没来", "现经办 HR 或到岗确认人", "申请改入职日期", "CHANGE_PLAN")
	p.Tab = "待到岗"
	return p
}
