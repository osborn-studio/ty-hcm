// 人事审批迁移复用固定流程判定，仅返回上层需要持久化的审批信号。
package per

import "go-wind-admin/app/admin/service/internal/flow"

// ApprovalMove 描述一次成功审批动作产生的任务、预占及待执行变化。
type ApprovalMove struct {
	Next        flow.Revision // 流程判定后的新修订。
	CloseTask   bool          // 原待办已处理或受阻。
	OpenTask    bool          // 新待办已经唯一指派。
	HoldSeat    bool          // 合法送审需要建立预约预占。
	ReleaseSeat bool          // 退回或撤回需要按本修订释放未转实预占。
	Ready       bool          // 终审批准需要建立待执行指令。
}

// MoveApproval 纯函数复用流程决定，并映射审批相关副作用信号。
func MoveApproval(r flow.Revision, c flow.Decision, reserve bool) (ApprovalMove, error) {
	switch c.Action {
	case "SUBMIT", "APPROVE", "RETURN", "WITHDRAW", "REVISE", "SUSPEND", "REASSIGN", "EXCEPTION_RETURN":
	default:
		return ApprovalMove{}, flow.ErrInvalid
	}
	// 所有版本、代次、原人及状态判定统一交给固定流程。
	next, err := flow.Decide(r, c)
	if err != nil {
		return ApprovalMove{}, err
	}
	// 首节点解析失败虽然保留草稿，但不能作为成功受理返回。
	if c.Action == "SUBMIT" && next.State == "DRAFT" && next.IssueCode != "" {
		return ApprovalMove{}, flow.BizException(next.IssueCode)
	}
	return approvalSignals(r, next, reserve), nil
}

// approvalSignals 关闭旧任务和打开独立后继任务的信号分开记录。
func approvalSignals(r, next flow.Revision, reserve bool) ApprovalMove {
	move := ApprovalMove{
		Next:        next,
		CloseTask:   r.State == "PENDING",
		OpenTask:    next.State == "PENDING",
		ReleaseSeat: next.State == "RETURNED" || next.State == "WITHDRAWN",
		Ready:       next.State == "APPROVED",
	}
	// 只有合法送审且当前政策要求预占时才持有名额。
	move.HoldSeat = reserve && r.State == "DRAFT" && next.State == "PENDING"
	return move
}
