package directory

import (
	"fmt"
	api "go-wind-admin/api/gen/go/hcm/service/v1"
	"go-wind-admin/app/admin/service/internal/flow"
	"time"
)

// canAudit 事件查询独立授权，普通管理人不隐含该权限。
func (t *ticket) canAudit() bool { return t.allow(t.me, "audit") }

// assigned 只将有效成员本人的当期待办投影至工作台。
func (t *ticket) assigned() bool { return t.Value.Assignee == workActor(t.me) && t.live() }

// handled 仅本人曾处理且仍具有原动作资格时允许回查。
func (t *ticket) handled() bool {
	for _, task := range t.tasks {
		if (task.State == "APPROVED" || task.State == "RETURNED") && valueOf(task.HandledBy) == int64(t.Actor.UserID) &&
			valueOf(task.AssigneeBindingID) == t.me.BindingID && t.allow(t.me, task.NodeCode) {
			return true
		}
	}
	return false
}

// repairer 异常处置与原经办人隔离，不允许借恢复权限审批。
func (t *ticket) repairer() bool {
	return t.me != nil && t.Value.Owner.PersonKey != t.me.Person && t.allow(t.me, "recover")
}

// visible 列表、详情、历史、文件共用当前权限。
func (t *ticket) visible() bool {
	return t.me != nil && (t.owner() || t.successor() || t.assigned() || t.handled() || t.canAudit() || t.repairer() || t.exceptional())
}

// actions 按最新原单和独立操作授权生成按钮。
func (t *ticket) actions() []string {
	if !t.current() {
		return nil
	}
	a := t.ownerActions()
	if t.assigned() {
		a = append(a, "APPROVE")
		if t.allow(t.me, "return") {
			a = append(a, "RETURN")
		}
	}
	return t.repairs(a)
}

// ownerActions 按钮不授予流程能力，服务端对同一身份复核。
func (t *ticket) ownerActions() []string {
	if t.successor() {
		return []string{"REVISE"}
	}
	if !t.owner() {
		return nil
	}
	switch t.Value.State {
	case "DRAFT":
		if t.allow(t.me, "submit") {
			return []string{"SAVE", "VOID", "SUBMIT"}
		}
		return []string{"SAVE", "VOID"}
	case "PENDING", "BLOCKED":
		if t.allow(t.me, "withdraw") {
			return []string{"WITHDRAW"}
		}
	case "RETURNED", "WITHDRAWN":
		return []string{"REVISE"}

	}
	return nil
}

// executionActions 未到期不能派发，不确定结果只能回查。
func (t *ticket) executionActions() []string {
	if t.execution == nil || !t.owner() && !t.repairer() {
		return nil
	}
	switch t.execution.State {
	case "READY":
		if !t.Now.Before(t.execution.DueAt) {
			return []string{"DISPATCH"}
		}
	case "CHECKING":
		return []string{"CHECK"}
	case "BLOCKED":
		if t.repairer() {
			if t.ended {
				return []string{"TERMINATE"}
			}
			return []string{"RESTORE"}
		}
	}
	return nil
}

// item 仅获权后提供摘要，不投影其他业务、账套或人员资料。
func (t *ticket) item() *api.WorkItem {
	r, v := t.row, t.Value
	a := t.Form.Organization
	row := &api.WorkItem{CaseId: r.CaseID, Revision: v.Number, Version: v.Version, Title: a.Name, State: v.State, AcceptNo: valueOf(r.AcceptNo),
		Step: v.Step, Generation: v.Generation, Issue: v.IssueCode, EffectiveOn: a.EffectiveOn, Business: t.Form.Business,
		UpdatedAt: r.UpdatedAt.UTC().Format(time.RFC3339Nano), Actions: t.actions(), Mine: t.owner(), Pending: t.assigned(), Handled: t.handled(), Reason: v.Reason}
	if row.Title == "" {
		row.Title = fmt.Sprintf("组织申请 #%d", r.CaseID)
	}
	if v.State == "PENDING" && !t.live() {
		row.Issue = "FLOW_ASSIGNEE_CHANGED"
	}
	if e := t.execution; e != nil {
		row.Execution, row.ExecutionVersion, row.ResultRef, row.Issue = e.State, e.Version, valueOf(e.ResultRef), valueOf(e.IssueCode)
		row.UpdatedAt = e.UpdatedAt.UTC().Format(time.RFC3339Nano)
	}
	return row
}

// describe 展示获权的审批人姓名，不返回人员键。
func (t *ticket) describe(a flow.Actor) string {
	m := t.team.Members[a.MemberID]
	if m == nil || workActor(m) != a {
		return "原经办人"
	}
	return m.Name
}

// repairs 异常恢复与执行授权单独处理。
func (t *ticket) repairs(a []string) []string {

	if t.repairer() {
		if t.Value.State == "PENDING" && !t.live() {
			a = append(a, "SUSPEND")
		}
		if t.Value.State == "BLOCKED" {
			a = append(a, "REASSIGN")
		}
	}
	if t.exceptional() {
		a = append(a, "EXCEPTION_RETURN")
	}
	return append(a, t.executionActions()...)

}
