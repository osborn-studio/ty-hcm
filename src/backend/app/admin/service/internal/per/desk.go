// 人事工作台只投影服务端核实过的阶段和当前动作，不在列表中参与审批或授予权限。
package per

import "slices"

// DeskCase 按原单、当前修订及执行结果还原的展示事实，阶段是内部展示分类。
type DeskCase struct {
	Tenant      int64            // 当前企业
	Business    string           // 人事业务标识
	Kind        string           // 入职、异动或离职
	Stage       string           // 最后已知阶段
	Subject     string           // 本人归根标识
	Unknown     bool             // 对应执行尚无明确结果
	Pool        DeskPool         // 审批环节的当前候选
	Detail      DeskDetail       // 已按当前字段权限裁剪的内部详情
	Transfer    bool             // 经办人失效或须跨范围转办
	Reported    bool             // 已核实员工确实来过
	NameReview  bool             // 需要另一位 HR 先核实
	ByHR        bool             // 经办代录
	Response    string           // 代录后的本人确认
	StaffNo     string           // 仅正式入职后有值
	Arrangement EntryArrangement // 可供本人查看的只读用工安排
}

// DeskPool 人数由授权层按原待办及原规则去重重算，不能以未查冒充重查无人。
type DeskPool struct {
	Live    int  // 原待办剩余合格人员
	Checked bool // 是否已按原规则重查
	New     int  // 重查可派人数
}

// DeskAccess 是授权层对该单据本次访问的判定，不能接收界面声明。
type DeskAccess struct {
	Tenant     int64    // 授权企业
	Root       string   // 当前有效绑定归根
	Current    bool     // 仍有权查阅本单及当前范围
	Self       bool     // 仅本人专用入口
	Direct     bool     // 本人直接资格优先于受托
	Principal  string   // 获准显示的被代理人
	ShowDetail bool     // 有权查看已裁剪内部详情
	Allowed    []string // 本次获准的动作，办理时仍须重验
}

// DeskDetail 不包含员工自助视图，禁止将此对象下发给本人。
type DeskDetail struct {
	Difference string // 已获准查看的差异
	Missing    string // 具体缺项
	Reason     string // 退回或受阻原因
	Opinion    string // 本次可见意见
	Duplicate  string // 获权查阅的核对结果
}

// DeskProgress 管理端当前进度，单据本身与办理权限分离。
type DeskProgress struct {
	Label     string     // 办理进度
	Tab       string     // 门店列表页签
	Waiting   string     // 当前处理角色
	Next      string     // 下一步说明
	Actions   []string   // 可显示的当前动作
	Detail    DeskDetail // 当前仍可见的差异及原因
	ActingFor string     // 实际代理来源
	Fill      string     // 填写方及本人确认
}

// usable 过期、企业错配或组织任务均按不可见处理。
func (q DeskCase) usable(v DeskAccess) bool {
	return q.Business == "PER" && q.Tenant > 0 && q.Tenant == v.Tenant && v.Current && independentPerson(v.Root) &&
		(q.Kind == "ENTRY" || q.Kind == "MOVE" || q.Kind == "EXIT")
}

// Progress 只投影管理视角，员工本人和代本人查本人不能通过此路径获得内部意见。
func (q DeskCase) Progress(v DeskAccess) (DeskProgress, bool) {
	if !q.usable(v) || v.Self || q.Subject == v.Root || !v.Direct && v.Principal != "" && v.Principal == q.Subject {
		return DeskProgress{}, false
	}
	p := q.stageProgress()
	if p.Label == "" {
		return DeskProgress{}, false
	}
	return q.decorate(p, v), true
}

// decorate 未核实的结果不能显示执行失败或保留原操作。
func (q DeskCase) decorate(p DeskProgress, v DeskAccess) DeskProgress {
	if q.Unknown {
		p = q.checking(p.Tab)
	} else if v.ShowDetail {
		p.Detail = q.Detail
	}
	// 本人直接具有资格时不显示受托来源。
	if !v.Direct {
		p.ActingFor = v.Principal
	}
	if q.Kind == "ENTRY" && q.Stage != "DRAFT" {
		p.Fill = q.filler()
	}
	p.Actions = v.permitted(p.Actions)
	return p
}

// permitted 始终取交集，输入许可不能为终态增补操作。
func (v DeskAccess) permitted(options []string) []string {
	var actions []string
	for _, action := range options {
		if slices.Contains(v.Allowed, action) {
			actions = append(actions, action)
		}
	}
	return actions
}

// stageProgress 共用审批状态，其他状态按单据种类解释。
func (q DeskCase) stageProgress() DeskProgress {
	if q.Stage == "PENDING" || q.Stage == "BLOCKED" {
		return q.approvalProgress()
	}
	if q.Kind == "ENTRY" {
		return q.entryProgress()
	}
	return q.otherProgress()
}

// checking 改期只查原改期，正式办理未知也不显示业务操作或查验材料。
func (q DeskCase) checking(tab string) DeskProgress {
	// 终态只能来自明确回执，未知回到各自待确认页签。
	if q.Stage == "APPLIED" || q.Stage == "CANCELLED" || q.Stage == "FAILED" {
		switch q.Kind {
		case "MOVE":
			tab = "待生效"
		case "EXIT":
			tab = "待离职"
		case "ENTRY":
			tab = "待到岗"
		}
	}
	// 改期与原业务分开回查。
	action := "QUERY"
	if q.Stage == "DATE_FAILED" || q.Stage == "DATE_PENDING" {
		action = "QUERY_DATE"
	}
	return DeskProgress{Label: "正在核对结果", Tab: tab, Waiting: "等系统核对", Next: "回查原结果", Actions: []string{action}}
}

// approvalProgress 有一位原候选时仍由原待办办理。原待办无人需重查后才能决定重派或终止。
func (q DeskCase) approvalProgress() DeskProgress {
	if q.Pool.Live < 0 || q.Pool.New < 0 {
		return DeskProgress{}
	}
	p := DeskProgress{Tab: "审批中", Label: "审批中", Waiting: "审批人", Next: "同意或退回", Actions: []string{"APPROVE", "RETURN", "WITHDRAW"}}
	if q.Pool.Live > 0 {
		if q.ByHR && q.Response == "DISPUTED" {
			p.Next, p.Actions = "退回或撤回核实", []string{"RETURN", "WITHDRAW"}
		}
		return p
	}
	return q.recovery(p)
}

// recovery 失权重查和无人终止是互斥的选项，不按当前操作人能否审批推断。
func (q DeskCase) recovery(p DeskProgress) DeskProgress {
	p.Label, p.Waiting = "审批卡住", "负责处理的人"
	p.Next, p.Actions = "按原规则重查审批人", []string{"LOOKUP", "WITHDRAW"}
	if q.Pool.Checked && q.Pool.New > 0 {
		p.Next, p.Actions = "换审批人", []string{"REASSIGN", "WITHDRAW"}
	}
	if q.Pool.Checked && q.Pool.New == 0 {
		p.Next, p.Actions = "终止审批", []string{"EXCEPTION_RETURN", "WITHDRAW"}
	}
	return p
}

// otherProgress 只显示已核实的异动和离职流程，不能从已过日期推断生效。
func (q DeskCase) otherProgress() DeskProgress {
	switch q.Stage {
	case "DRAFT", "RETURNED", "WITHDRAWN":
		p := deskStep("待提交", "经办 HR", "修改后提交", "EDIT", "SUBMIT")
		return q.transferStep(p)
	// 通过后不能重开草稿。
	case "READY", "APPLIED":
		return q.effectiveStep()
	case "FAILED":
		return deskStep("没办成", "独立处置人", "核实后继续或终止", "CONTINUE", "TERMINATE")
	case "CANCELLED":
		return deskStep("已取消", "没有", "查看", "VIEW")
	default:
		return DeskProgress{}
	}
}

// effectiveStep 按确认结果区分实际已办和待办。
func (q DeskCase) effectiveStep() DeskProgress {
	if q.Kind == "MOVE" {
		if q.Stage == "READY" {
			return deskStep("待生效", "生效确认人", "确认生效", "APPLY", "REQUEST_CANCEL", "CONFIRM_CANCEL")
		}
		return deskStep("已生效", "没有", "查看", "VIEW")
	}
	if q.Stage == "READY" {
		return deskStep("待离职", "离职确认人", "确认离职", "CONFIRM_EXIT")
	}
	return deskStep("已离职", "没有", "查看", "VIEW")
}

// deskStep 默认以当前状态作为页签，入职细分项另归组。
func deskStep(label, waiting, next string, actions ...string) DeskProgress {
	return DeskProgress{Label: label, Tab: label, Waiting: waiting, Next: next, Actions: actions}
}

// transferStep 只由允许接手的状态调用，不从经办人失权推断接手人能代执行。
func (q DeskCase) transferStep(p DeskProgress) DeskProgress {
	if q.Transfer {
		p.Next, p.Waiting, p.Actions = "转有权限的 HR", "负责处理的人", []string{"TAKE_OVER"}
	}
	return p
}
