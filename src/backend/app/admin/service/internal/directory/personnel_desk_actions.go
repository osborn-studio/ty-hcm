// 工作台只在已核对的当前登记修订上计算业务动作，不把旧执行指令名当成办理资格。
package directory

import (
	"slices"

	api "go-wind-admin/api/gen/go/hcm/service/v1"
	"go-wind-admin/app/admin/service/internal/flowstore"
	"go-wind-admin/app/admin/service/internal/perstore"
)

// stageActions 退回的新修订与待执行批准单分别重看经办、指令及操作许可。
func (t *approvalTicket) stageActions(w Workflow, i *api.WorkItem) {
	if !deskCurrent(t, i) || t.owners.docket.Kind != "ENTRY" || i.Execution == "CHECKING" {
		return
	}
	d := t.owners.docket
	switch d.Stage {
	case "RETURNED":
		if !i.Mine || !t.currentOwner() || t.body.Handover || w.restrictLegacy(t, "REVISE") {
			return
		}
		// 当前经办有原店的用工安排修改资格，代录另按实际填写方式判断。
		if i.State == "DRAFT" || i.State == "RETURNED" && slices.Contains(i.Actions, "REVISE") {
			i.Actions = append(i.Actions, "EDIT_JOB", "RETURN_FIELDS")
			if d.FillMode == "PROXY" {
				i.Actions = append(i.Actions, "EDIT_PROXY")
			}
		}
	case "ARRIVAL":
		t.arrivalActions(w, i)
	}
}

// arrivalActions 只有当前批准修订的有效指令可核到岗。取消权限不能替代未入职核准。
func (t *approvalTicket) arrivalActions(w Workflow, i *api.WorkItem) {
	if i.State != "APPROVED" || i.Execution != "READY" || t.partyRoot(t.me.Person) == t.partyRoot(t.owners.docket.SubjectKey) {
		return
	}
	e, err := flowstore.Read(t.execution, t.Value.Owner.PersonKey)
	if err != nil || !t.validInstruction(e) || e.State != "READY" || e.TerminateCommandID != 0 || e.AttemptNo != 0 || e.IssueCode != "" {
		return
	}
	x := entryExecution{approvalTicket: t, current: e}
	if i.Mine && t.currentOwner() && !w.restrictLegacy(t, "REVISE") {
		i.Actions = append(i.Actions, "CHANGE_PLAN")
	}
	x.inspectionActions(w, i)
}

// inspectionActions 提前到店可查验，按原日办理仍须到期。
func (x *entryExecution) inspectionActions(w Workflow, i *api.WorkItem) {
	t := x.approvalTicket
	inspect := x.entryOperator("DISPATCH") && !w.restrictLegacy(t, "DISPATCH")
	if inspect {
		i.Actions = append(i.Actions, "MISMATCH")
	}
	if !t.proxyReady() {
		return
	}
	if inspect && x.rescheduleArrivalPermit() {
		i.Actions = append(i.Actions, "ACTUAL_DATE", "CHANGE_PLAN")
	}
	if inspect && !t.Now.Before(x.current.DueAt) {
		i.Actions = append(i.Actions, "ARRIVED")
	}
	// 未入职可提前确认，单独按未到权限和整单报到事实判断。
	if !w.restrictLegacy(t, "NO_SHOW") && x.entryOperator("NO_SHOW") && x.loadRegistered("NO_SHOW") == nil && x.mayRecordAbsence() == nil {
		i.Actions = append(i.Actions, "NO_SHOW")
	}
}

// proxyReady 本人有异议或尚未完成确认、当面核实的代录单不开放已到岗和实际改期。
func (t *approvalTicket) proxyReady() bool {
	d := t.owners.docket
	required, err := perstore.NeedsEntryConfirmation(t.ctx, t.Tx, d)
	if err != nil {
		return false
	}
	if !required {
		return true
	}
	p, err := perstore.ProxyStatus(t.ctx, t.Tx, d)
	return err == nil && p.Ready()
}
