// 三条属性轴独立授权。旧入职授权和入职审批不能办理异动。
package directory

import (
	"fmt"

	api "go-wind-admin/api/gen/go/hcm/service/v1"
	"go-wind-admin/app/admin/service/internal/flow"
	"go-wind-admin/app/admin/service/internal/policy"
	"go-wind-admin/app/admin/service/internal/roles"
)

// termAction 只将被核准的业务动作映射到提交入口。
func termAction(axis string) string {
	switch axis {
	case "RESOLUTION":
		return "resolve"
	case "EXIT":
		return "exit"
	case "SECONDMENT", "PART_TIME", "END_PART", "END_SUPPORT":
		return "secondment"
	case "TRANSFER":
		return "transfer"
		// 普通属性分别按动作核验。
	case "STATUS":
		return "regularize"
	case "GRADE":
		return "promote"
	case "RELATION":
		return "relation_change"
	case "PAY_BASIS":
		return "pay_change"
	}
	return ""
}

// termFields 只有对应异动动作才能写属性，一般入职和其他异动不授予资格。
func (t *approvalTicket) termFields(q *policy.Request) {
	if t.body.Term.Axis == "TRANSFER" || additionalAssignment(t.body.Term.Axis) || endAssignment(t.body.Term.Axis) {
		transferFields(q, termAction(t.body.Term.Axis))
		return
	}
	q.Fields = map[string]string{"employmentNo": "read", "effectiveOn": "read", "term": "read"}
	if t.specialFields(q) {
		return
	}
	// 首次发起按属性轴改写提交动作，其余照常挂到表单动作后。
	if q.Action == "entry" {
		q.Action = termAction(t.body.Term.Axis)
		q.Fields["term"] = "write"
		return
	}
	q.Action = t.body.form() + "_" + q.Action
	t.restoreApproval(q)
}

// specialFields 合拆只读双方身份，调薪只核工资字段，关联送审独立授权。
func (t *approvalTicket) specialFields(q *policy.Request) bool {
	if t.body.Pair != nil && (q.Action == "entry" || q.Action == "approve") {
		q.Fields["name"], q.Fields["identity.number"] = "read", "read"
	}
	// 只在发起和终审时要求工资字段，执行人仅有到期确认权。
	if t.salaryMove() && (q.Action == "entry" || q.Action == "approve") {
		salaryFields(q)
		return true
	}
	// 关联送审不能重写为原始离职发起。
	if q.Action == "reschedule_exit" || q.Action == "cancel_exit" || q.Action == "restore_exit" {
		q.Fields["term"], q.Flow = "write", "submit"
		return true
	}
	return false
}

// personnelTitle 不把异动待办误标为入职。
func (t *approvalTicket) personnelTitle() string {
	if t.sourceKind() == "ENTRY_DATE" {
		return "入职改期"
	}
	if t.body.Profile != nil {
		return "姓名证件更正"
	}
	if title := deskTitles[t.deskDocument()]; title != "" {
		return title
	}
	if t.body.History != nil {
		return "核对在职员工名单"
	}
	return t.standardTitle()
}

// deskTitles 同一路由下方向不同的申请各用独立标题，事项筛选沿用中文标题。
var deskTitles = map[string]string{
	"MERGE": "合并档案", "SPLIT": "撤销误合并", "END_SUPPORT": "支援提前结束",
	"RESCHEDULE_EXIT": "改离职日期", "CANCEL_EXIT": "取消离职",
	"RESTORE_EXIT": "离职日期延后", "REVOKE_EXIT": "撤销离职",
}

// deskDocument 使用单据冻结的办理意图，避免按当前人员状态反推历史方向。
func (t *approvalTicket) deskDocument() string {
	if link := t.body.ExitLink; link != nil {
		if link.Action == "RESTORE_EXIT" && link.Revoke {
			return "REVOKE_EXIT"
		}
		return link.Action
	}
	// 合并与撤销共用归属审批，方向以送审时的原凭据为准。
	if p := t.body.Term; p != nil {
		if t.body.Pair != nil && p.Axis == "RESOLUTION" {
			return p.Value
		}
		if p.Axis == endSupportAxis {
			return p.Axis
		}
	}
	return ""
}

// standardTitle 常规单据以业务类型展示。
func (t *approvalTicket) standardTitle() string {
	if t.body.Term == nil {
		return "员工入职"
	}
	if t.body.Term.Axis == "EXIT" {
		return "员工离职"
	}
	if t.body.Term.Axis == "RESOLUTION" {
		return "身份更正"
	}
	if t.body.Selection != nil && t.body.Selection.Promotion {
		return "晋升"
	}
	return "员工异动"
}

// sourceKind 同雇佣的三条属性轴分别防重。
func (t *approvalTicket) sourceKind() string {
	if t.owners != nil && t.owners.docket.Kind == "ENTRY_DATE" {
		return "ENTRY_DATE"
	}
	if t.body.History != nil {
		return "HISTORY"
	}
	if t.body.Profile != nil {
		return "IDENTITY"
	}
	if t.body.Term != nil {
		return t.body.Term.Axis
	}
	return "ENTRY"
}

// crossStore 只有实际更换门店才增加接收确认。同店换公司按两侧授权、一步终审处理。
func (t *approvalTicket) crossStore() bool {
	d := t.body.Term.OtherSide()
	return d != nil && d.Store != t.body.Term.Store
}

// handlerCode 异动只能进入对应的本地处理方。
func (t *approvalTicket) handlerCode() string {
	if t.body.Term != nil {
		return "PER_TERM"
	}
	return "PER_ENTRY"
}

// termPrefix 按雇佣识别同轴在办预约，固定长度摘要隔离相似编号。
func (t *approvalTicket) termPrefix() string { return orgDigest(t.body.Term.Job) }

// claimKey 同一雇佣的独立原单可以顺序生效，原单自身的改版仍须走更正。
func (t *approvalTicket) claimKey() string {
	if t.body.Term != nil {
		if t.body.Replacement != nil {
			return t.termPrefix() + orgDigest("EXIT_REPLACE", t.row.CaseID)
		}
		return t.termPrefix() + t.body.Key
	}
	return t.body.Key
}

// termReceipt 独立权限只显示已获权的业务引用。
func (t *approvalTicket) termReceipt(out *api.PersonnelApprovalReceipt) {
	p := t.body.Term
	if p == nil {
		return
	}
	if l := t.body.ExitLink; l != nil {
		out.TermAxis, out.EmploymentNo, out.AssignmentLast = l.Action, p.Job, l.Last
		return
	}
	out.TermAxis, out.EmploymentNo, out.TermValue, out.EffectiveOn = p.Axis, p.Job, p.Value, p.Day
	// 提前结束回读原自然止日，所选末日仍在生效日字段。
	if endAssignment(p.Axis) {
		out.AssignmentLast = p.NaturalLast
	}
	// 工资密文引用和未获权的离职原因都不进入回执。
	if t.salaryMove() || p.Axis == "EXIT" && t.owners != nil && !t.showExitReason {
		out.TermValue = ""
	}
	// 离职与接收回执使用各自的核准字段。
	t.showTermResult(out)
}

// showTermResult 交接指令只投影原业务凭据。
func (t *approvalTicket) showTermResult(out *api.PersonnelApprovalReceipt) {
	p := t.body.Term
	// 合拆首次建单只核对双方身份，不展示被并入方的身份更正明细。
	if p.Resolution != nil && t.body.Pair == nil {
		out.ResolutionItems = p.Resolution.Receipt()
	}
	if p.Axis == "EXIT" {
		t.showExit(out)
	}
	if p.Target != nil {
		t.showTransfer(out)
	}
	if p.Axis == "PAY_BASIS" && t.execution != nil && t.execution.State == "APPLIED" {
		out.HandoffId = t.handoffKey()
	}
}

// handoffKey 只以业务修订生成一次下游交接号。
func (t *approvalTicket) handoffKey() string { return fmt.Sprintf("PER-PAY-%d", t.row.ID) }

// SalaryRights 一人一份完整范围的 0012 逐项核验结果，不从角色或接收资格推断。
type SalaryRights struct {
	ReadBefore bool // 原金额查看
	ReadAfter  bool // 新金额查看
	Write      bool // 工资写入
	Handle     bool // 调薪经办
	Approve    bool // 调薪批准
}

// SalaryReview 只接服务端重查的当事人、原始绑定、实际审批节点及各自权限。
type SalaryReview struct {
	Subject                      string          // 同一自然人归并键
	Handler, Current             flow.Actor      // 冻结提交人与当次原绑定
	Principal, Approver          flow.Actor      // 本节点应办与实办，执行和续办须来自原批准
	Handling                     SalaryRights    // 当前原提交人完整资格
	PrincipalRights, FinalRights SalaryRights    // 应办及实际批准者各自的完整资格
	Final                        flow.Resolution // 单一最终核准节点，含当前委托及动作授权
	Permanent                    bool            // 已核实无法继续，转独立终止重审
}

// Check 录入先核原经办，其余关键阶段同时核实获选的最终审批人。
func (r SalaryReview) Check(stage string) error {
	h := r.Handler
	// 不允许换账号、以本人名义自办或在原绑定失效后续办。
	if r.Permanent || r.Subject == "" || h.PersonKey == "" || h.PersonKey == r.Subject || h.MemberID == 0 || h.BindingID <= 0 || r.Current != h {
		return roles.ErrForbidden
	}
	if !r.Handling.ReadBefore || !r.Handling.ReadAfter || !r.Handling.Write || !r.Handling.Handle {
		return roles.ErrForbidden
	}
	switch stage {
	case "DRAFT":
		return nil
	case "SUBMIT", "APPROVE", "EXECUTE", "RESUME":
		return r.checkApproval()
	default:
		return roles.ErrInvalid
	}
}

// canApprove 调薪经办权、普通审批和门店接收均不能代替调薪审批。
func (s SalaryRights) canApprove() bool {
	return s.ReadBefore && s.ReadAfter && s.Approve
}

// checkApproval 复用审批节点的自然人回避、实际委托范围和生效时刻核对。
func (r SalaryReview) checkApproval() error {
	node := r.Final
	if node.SubmitterKey != r.Handler.PersonKey || len(node.Candidates) != 1 {
		return roles.ErrForbidden
	}
	if !r.PrincipalRights.canApprove() || !r.FinalRights.canApprove() {
		return roles.ErrForbidden
	}
	// 不能更换委托人或换另一位合格人复用既有批准。
	if node.Candidates[0].Principal != r.Principal || r.Principal.PersonKey == r.Subject || r.Approver.PersonKey == r.Subject {
		return roles.ErrForbidden
	}
	actual, err := flow.Resolve(node)
	if err != nil || actual != r.Approver {
		return roles.ErrForbidden
	}
	return nil
}

// moveLabel 应用原单选择的业务名称，调岗授权和互斥轴保持不变。
func (p entryPayload) moveLabel() string {
	if p.Term == nil {
		return ""
	}
	if p.Term.Axis == "TRANSFER" && p.Selection != nil && p.Selection.Promotion {
		return "晋升"
	}
	return pageChanges[p.Term.Axis]
}
