// 人事工作台只提供用户在当前版本可发起的执行操作，确认仍需二次复核。
package directory

import (
	api "go-wind-admin/api/gen/go/hcm/service/v1"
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
	if !t.Now.Before(t.current.DueAt) {
		options = append(options, "DISPATCH")
	}
	if t.current.AttemptNo == 0 && t.current.IssueCode == "" {
		options = append(options, "CANCEL")
	}
	return options
}
