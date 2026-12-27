// 我的入职使用独立的本人字段白名单，禁止复用管理进度及其差异、意见和代理数据。
package per

// EntryArrangement 本人只读用工安排，金额须经本人用途授权后传入。
type EntryArrangement struct {
	Company       string // 公司
	Store         string // 门店
	Position      string // 岗位
	Department    string // 部门
	Location      string // 工作地点
	Supervisor    string // 建议上级
	Relation      string // 用工类型
	Start         string // 本次入职日期
	PreviousStart string // 改期前原日期
	TrialUntil    string // 试用期结束日
	PayAmount     string // 本人工资金额
	PayUnit       string `json:",omitempty"` // 工资组核准的计薪单位
	Currency      string `json:",omitempty"` // 对应币种
}

// EntrySelf 仅供本人阅读的安排和下一步，不持有内部对象。
type EntrySelf struct {
	Arrangement *EntryArrangement // 取消后不再可见
	Hint        string            // 本人可读的提示
	StaffNo     string            // 已入职工号
	Actions     []string          // 本人允许办理的操作
}

// MyEntry 按企业和当前本人绑定检查，别人的单据和已失效入口都不返回内容。
func (q DeskCase) MyEntry(v DeskAccess) (EntrySelf, bool) {
	if !q.usable(v) || q.Kind != "ENTRY" || !v.Self || v.Principal != "" || q.Subject != v.Root || q.Stage == "DRAFT" {
		return EntrySelf{}, false
	}
	if q.stageProgress().Label == "" {
		return EntrySelf{}, false
	}
	// 已取消后只保留提示，不回传安排和金额。
	if q.Stage == "CANCELLED" {
		return EntrySelf{Hint: q.cancelHint()}, true
	}
	// 安排按值复制，工号只给已确认的正式结果。
	arrangement := q.Arrangement
	p := EntrySelf{Arrangement: &arrangement, Hint: q.employeeHint()}
	if q.Stage == "APPLIED" && !q.Unknown {
		p.StaffNo = q.StaffNo
	}
	p.Actions = v.permitted(q.employeeActions())
	return p, true
}

// employeeHint 退回原因、同名、编制和内部查证不能拼入员工提示。
func (q DeskCase) employeeHint() string {
	if q.Unknown || q.Stage == "DATE_PENDING" || q.Stage == "DATE_FAILED" {
		return "公司正在核实办理结果"
	}
	switch q.Stage {
	case "PENDING", "BLOCKED":
		return "公司正在审批"
	case "FAILED":
		return "已报到，正在办理"
	case "ARRIVAL_LOCKED":
		return "已报到，公司正在核实入职日期"
	// 改期未生效回到原待到岗。
	case "ARRIVAL", "ARRIVAL_PLAN", "DATE_RETURNED", "DATE_WITHDRAWN", "DATE_STOPPED":
		return "待到岗"
	case "APPLIED":
		return "已入职"
	default:
		return q.fillingHint()
	}
}

// employeeActions 本人提交后不可自行修改，补交字段由资料入口再次核对。
func (q DeskCase) employeeActions() []string {
	if q.Unknown {
		return nil
	}
	// 代录后本人不能继续修改已交资料。
	if q.ByHR {
		return q.confirmationActions()
	}
	switch q.Stage {
	case "FILL":
		return []string{"SAVE", "SUBMIT"}
	case "SUPPLEMENT":
		return []string{"SUPPLEMENT", "CONFIRM"}
	default:
		return nil
	}
}

// cancelHint 不带出取消原因或原资料。
func (q DeskCase) cancelHint() string {
	if q.Unknown {
		return "公司正在核实办理结果"
	}
	if q.Reported {
		return "已报到，本次入职未办成，请联系 HR"
	}
	return "这次入职已取消，如已到岗请马上联系 HR"
}

// fillingHint 本人只见可办理提示，不读取管理端的资料比对。
func (q DeskCase) fillingHint() string {
	if q.Stage != "FILL" && q.Stage != "SUPPLEMENT" {
		return "公司正在核验资料"
	}
	if q.ByHR {
		return "由 HR 代录"
	}
	if q.Stage == "SUPPLEMENT" {
		return "请补交或确认指定资料"
	}
	return "请填写本人资料"
}

// confirmationActions 代录后只能核实，已经确认或存在异议时不能直接改回。
func (q DeskCase) confirmationActions() []string {
	switch q.Stage {
	case "VERIFY", "RETURNED", "WITHDRAWN", "PENDING", "ARRIVAL":
		switch q.Response {
		case "", "UNCONFIRMED", "CORRECTED", "UPHELD":
			return []string{"CONFIRM", "DISPUTE"}
		}
	}
	return nil
}
