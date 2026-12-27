// 三条属性轴独立授权。旧入职授权和入职审批不能办理异动。
package directory

import (
	"fmt"
	api "go-wind-admin/api/gen/go/hcm/service/v1"
	"go-wind-admin/app/admin/service/internal/policy"
)

// termAction 只将被核准的业务动作映射到提交入口。
func termAction(axis string) string {
	switch axis {
	case "RESOLUTION":
		return "resolve"
	case "EXIT":
		return "exit"
	case "SECONDMENT", "PART_TIME":
		return "secondment"
	case "TRANSFER":
		return "transfer"
		// 普通属性分别按动作核验。
	case "STATUS":
		return "regularize"
	case "GRADE":
		return "promote"
	case "PAY_BASIS":
		return "pay_change"
	}
	return ""
}

// termFields 只有对应异动动作才能写属性，一般入职和其他异动不授予资格。
func (t *approvalTicket) termFields(q *policy.Request) {
	if t.body.Term.Axis == "TRANSFER" || additionalAssignment(t.body.Term.Axis) {
		transferFields(q, termAction(t.body.Term.Axis))
		return
	}
	q.Fields = map[string]string{"employmentNo": "read", "effectiveOn": "read", "term": "read"}
	// 关联送审独立授权，不能将其重写为原始离职发起。
	if q.Action == "reschedule_exit" || q.Action == "cancel_exit" || q.Action == "restore_exit" {
		q.Fields["term"], q.Flow = "write", "submit"
		return
	}
	if q.Action == "entry" {
		q.Action = termAction(t.body.Term.Axis)
		q.Fields["term"] = "write"
		return
	}
	q.Action = t.body.form() + "_" + q.Action
	t.restoreApproval(q)
}

// personnelTitle 不把异动待办误标为入职。
func (t *approvalTicket) personnelTitle() string {
	if t.body.Term == nil {
		return "人工入职"
	}
	return map[string]string{"RESOLUTION": "身份更正", "EXIT": "离职", "SECONDMENT": "跨店支援", "PART_TIME": "兼职", "TRANSFER": "调店与雇主转移", "STATUS": "试用转正", "GRADE": "晋级", "PAY_BASIS": "调薪交接"}[t.body.Term.Axis]
}

// sourceKind 同雇佣的三条属性轴分别防重。
func (t *approvalTicket) sourceKind() string {
	if t.body.History != nil {
		return "HISTORY"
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
	// 已登记离职默认不返回原因，取得专门字段资格才能投影。
	if p.Axis == "EXIT" && t.owners != nil && !t.showExitReason {
		out.TermValue = ""
	}
	// 离职与接收回执使用各自的核准字段。
	t.showTermResult(out)
}

// showTermResult 交接指令只投影原业务凭据。
func (t *approvalTicket) showTermResult(out *api.PersonnelApprovalReceipt) {
	p := t.body.Term
	if p.Resolution != nil {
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
