// 人事工作台按同一平台分页约束回读，只纳入当前授权下的原单。
package directory

import (
	"context"
	"fmt"
	api "go-wind-admin/api/gen/go/hcm/service/v1"
)

// PersonnelApprovalDesk 先按有效资格投影，再计数、分页和核对快照。
func (w Workflow) PersonnelApprovalDesk(ctx context.Context, q *api.DeskQuery) (*api.WorkDesk, error) {
	out := &api.WorkDesk{}
	if q == nil || !(pageFilter{q.Keyword, q.StoreId, q.From, q.To}).valid() || len(q.Matter) > 120 {
		return nil, ErrInvalid
	}
	err := w.run(ctx, false, false, func(x *workSession) error {
		out.BookId, out.Zone = fmt.Sprint(x.Actor.BookID), x.team.Book.TimeZone
		if err := x.deskPages(w, q, out); err != nil {
			return err
		}
		// 版本包括筛选条件、授权后的计数和实际结果，不带原始姓名。
		out.Snapshot = orgDigest("entry", x.Actor.UserID, x.Actor.BookID, x.Guard, q.Tab, q.Keyword, q.Matter, q.StoreId, q.From, q.To, out)
		if (q.Page > 1 || q.Snapshot != "") && q.Snapshot != out.Snapshot {
			return ErrPageChanged
		}
		return workPage(out, q)
	})
	return out, err
}

// approvalItem 受阻或已失效的代理任务绝不进入可批准列表。
func (t *approvalTicket) approvalItem() *api.WorkItem {
	v := t.Value
	draft := t.owners != nil && v.State == "DRAFT"
	if t.entryStore(t.body.Object) != t.body.Store || !draft && (t.row.FlowRuleID == nil || t.selectRule() != nil) {
		return nil
	}
	item := &api.WorkItem{CaseId: t.record.ID, Revision: v.Number, Version: v.Version, State: v.State, AcceptNo: valueOf(t.row.AcceptNo),
		Step: v.Step, Generation: v.Generation, Title: t.personnelTitle(), Business: "PER", EffectiveOn: t.body.Data.GetArrivalDate()}
	t.decorateApproval(item)
	item.Mine = t.currentOwner() && t.permit(t.me, "entry", "submit", "DRAFT")
	if item.Mine && (v.State == "RETURNED" || v.State == "WITHDRAWN") {
		item.Actions = append(item.Actions, "REVISE")
	}
	// 当前办理或跟进资格分别决定可操作项。
	t.approvalActions(item)
	if !item.Mine && !item.Pending && !item.Handled && len(item.Actions) == 0 {
		return nil
	}
	return item
}

// approvalActions 不将管理员视为当然审批人或恢复人员。
func (t *approvalTicket) approvalActions(out *api.WorkItem) {
	if t.poolActions(out) {
		return
	}
	if out.State != "PENDING" && out.State != "BLOCKED" {
		return
	}
	c, err := currentCandidate(t.approvalRoute(t.Value.Step))
	live := err == nil && t.activeCandidate(c)
	if t.canAct("WITHDRAW") {
		out.Actions = append(out.Actions, "WITHDRAW")
	}
	// 审批与独立退回分开判定。
	if live && t.canAct("APPROVE") {
		out.Pending = true
		out.Actions = append(out.Actions, "APPROVE")
		if t.canAct("RETURN") {
			out.Actions = append(out.Actions, "RETURN")
		}
	}
	t.recoveryActions(out, live, err == nil)
}

// recoveryActions 调整指派与例外处理只开放一个可办方向。
func (t *approvalTicket) recoveryActions(out *api.WorkItem, live, available bool) {
	if out.State == "PENDING" && !live && t.canAct("SUSPEND") {
		out.Actions = append(out.Actions, "SUSPEND")
	}
	if out.State == "BLOCKED" && available && t.canAct("REASSIGN") {
		out.Actions = append(out.Actions, "REASSIGN")
	}
	if out.State == "BLOCKED" && !available && t.canAct("EXCEPTION_RETURN") {
		out.Actions = append(out.Actions, "EXCEPTION_RETURN")
	}
}

// decorateApproval 已办事项也按当前授权重新过滤。
func (t *approvalTicket) decorateApproval(out *api.WorkItem) {
	if t.execution != nil {
		out.Execution = t.execution.State
		out.ExecutionVersion = t.execution.Version
		t.executionOptions(out)
	}
	for _, r := range t.tasks {
		if valueOf(r.HandledBy) != int64(t.Actor.UserID) || valueOf(r.AssigneeBindingID) != t.me.BindingID {
			continue
		}
		// 同一成员重新绑定不继承已办资格。
		if r.State == "APPROVED" && t.permit(t.me, r.NodeCode, r.NodeCode, "PENDING") {
			out.Handled = true
		}
		if r.State == "RETURNED" && t.permit(t.me, "return", r.NodeCode, "PENDING") {
			out.Handled = true
		}
	}
}
