// 人事工作台只提供用户在当前版本可发起的执行操作，确认仍需二次复核。
package directory

import (
	api "go-wind-admin/api/gen/go/hcm/service/v1"
	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/flowstore"
)

// executionOptions 批量读取的指令不在逐单循环中查库。
func (t *approvalTicket) executionOptions(out *api.WorkItem) {
	e, err := flowstore.Read(t.execution, t.Value.Owner.PersonKey)
	if err != nil || !t.validInstruction(e) || t.Value.State != "APPROVED" {
		return
	}
	w := entryExecution{approvalTicket: t, current: e}
	out.Issue = e.IssueCode
	for _, action := range w.availableEntry() {
		if w.entryOperator(action) {
			out.Actions = append(out.Actions, action)
		}
	}
}

// availableEntry 结果待核、终止封止中都只允许原号回查。
func (t *entryExecution) availableEntry() []string {
	e := t.current
	switch e.State {
	case "READY":
		return t.readyOptions()
	case "CHECKING":
		return []string{"CHECK"}
	case "BLOCKED":
		// 已有终止意图禁止恢复。
		if e.TerminateCommandID > 0 {
			return []string{"CHECK"}
		}
		return []string{"RESTORE", "TERMINATE"}
	case "TERMINATED":
		return []string{"REOPEN"}
	}
	return nil
}

// readyOptions 预约未到期没有派发入口。取消意图不得重复登记。
func (t *entryExecution) readyOptions() []string {
	var options []string
	if t.entryDue() {
		options = append(options, "DISPATCH")
	}
	if t.current.AttemptNo == 0 && t.current.IssueCode == "" {
		options = append(options, "CANCEL")
	}
	return options
}

// attachEntryDays 一次装入本批入职原单的改期安排，子单仍展示其本次申请日。
func (x *workSession) attachEntryDays(all []*approvalTicket) error {
	var runs []*ent.HcmExecution
	for _, t := range all {
		if t.execution != nil && t.owners != nil && t.owners.docket.Kind == "ENTRY" {
			runs = append(runs, t.execution)
		}
	}
	days, err := data.EntryPlanDays(x.ctx, x.Tx.Client(), runs)
	if err != nil {
		return err
	}
	// 仅供读侧展示和到岗按钮使用，执行仍须在锁内核对指令和批准依据。
	for _, t := range all {
		t.entryPlanDay = days[t.row.ID]
	}
	return nil
}

// entryDue 改期后按账套当地的新日开放到岗，未改期仍按原冻结时刻。
func (t *entryExecution) entryDue() bool {
	if t.entryPlanDay == "" {
		return !t.Now.Before(t.current.DueAt)
	}
	today, err := t.businessToday()
	return err == nil && today >= t.entryPlanDay
}
