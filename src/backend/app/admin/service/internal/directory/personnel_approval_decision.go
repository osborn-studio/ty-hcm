// 每次动作重新验证实办资格，不允许换人或换规则后沿用旧预览。
package directory

import (
	api "go-wind-admin/api/gen/go/hcm/service/v1"
	"go-wind-admin/app/admin/service/internal/flow"
	"go-wind-admin/app/admin/service/internal/per"
)

// approvalDecision 先校验当前步骤、依据和任务，再由平台决定迁移。
func (t *approvalTicket) approvalDecision(q *api.PersonnelApprovalAction) (per.ApprovalMove, error) {
	if q.Action == "APPROVE" && t.body.History != nil {
		if _, err := t.historyDigest(t.Value.Version); err != nil {
			return per.ApprovalMove{}, err
		}
	}
	v := t.Value
	c := flow.Decision{Action: q.Action, Actor: workActor(t.me), Authorized: true, Number: v.Number, ExpectedVersion: v.Version, Generation: v.Generation, Reason: q.Reason}
	if q.Action == "SUBMIT" {
		if err := t.approvalInput(&c); err != nil {
			return per.ApprovalMove{}, err
		}
	}
	// 资料更正终审前必须核清最新同名组，审批仍留在原步骤。
	if q.Action == "APPROVE" && t.body.Profile != nil && t.body.Profile.Field == "NAME" {
		if err := t.profileNamesReady(); err != nil {
			return per.ApprovalMove{}, err
		}
	}
	return t.decideAssignment(c)
}

// decideAssignment 登记过的新单使用同一修订和副作用判定，只替换指派依据。
func (t *approvalTicket) decideAssignment(c flow.Decision) (per.ApprovalMove, error) {
	if t.pool != nil {
		return t.poolMove(c)
	}
	// 恢复只能在原节点，不能选择新的目标。
	if err := t.checkAssignment(&c); err != nil {
		return per.ApprovalMove{}, err
	}
	return t.resolveMove(c)
}

// resolveMove 绑定当前规则、候选及全部可复核输入。
func (t *approvalTicket) resolveMove(c flow.Decision) (per.ApprovalMove, error) {
	v := t.Value
	c.Next = t.approvalRoute(v.Step + 1)
	if c.Action == "REASSIGN" {
		c.Next = c.Route
	}
	// 未登记的单人指派也须在送审时验证终审候选，不允许接收后才发现全员无权。
	if c.Action == "SUBMIT" && len(t.fixed.rule.Nodes) == 2 {
		if _, err := currentCandidate(t.approvalRoute(2)); err != nil {
			return per.ApprovalMove{}, ErrConflict
		}
	}
	move, err := per.MoveApproval(v, c, valueOf(t.seat.Reserve))
	if err != nil {
		return per.ApprovalMove{}, err
	}
	t.proof = orgDigest(t.Guard, t.record.Version, t.row.ID, v, c.Actor, c.Action, c.Reason, move.Next, t.fixed.row.ID, t.fixed.rule, routeMark(c.Route), routeMark(c.Next))
	return move, nil
}

// routeMark 不把每次核验变化的当前时刻放入凭据。
func routeMark(r flow.Resolution) string {
	c, err := currentCandidate(r)
	if err != nil {
		return "unavailable"
	}
	return orgDigest(c)
}

// checkAssignment 委托原件和处理人均须与保存的活动任务一致。
func (t *approvalTicket) checkAssignment(c *flow.Decision) error {
	if t.Value.Step == 0 {
		return nil
	}
	c.Route = t.approvalRoute(t.Value.Step)
	candidate, err := currentCandidate(c.Route)
	live := err == nil && t.activeCandidate(candidate)
	if (c.Action == "APPROVE" || c.Action == "RETURN") && !live {
		return ErrForbidden
	}
	// 已失效的指派只允许受阻，再按原规则重派。
	if c.Action == "SUSPEND" && !live {
		c.Route.Candidates = nil
	}
	c.Exceptional = c.Action == "EXCEPTION_RETURN" && err != nil
	return nil
}

// activeCandidate 核对原处理人、本人绑定、实办代次和委托编号。
func (t *approvalTicket) activeCandidate(c flow.Candidate) bool {
	if len(t.tasks) == 0 {
		return false
	}
	r := t.tasks[len(t.tasks)-1]
	return r.State == "OPEN" && r.StepNo == t.Value.Step && r.Generation == t.Value.Generation && c.Assignee == t.Value.Assignee &&
		valueOf(r.AssigneeMemberID) == int64(c.Assignee.MemberID) && valueOf(r.AssigneeBindingID) == c.Assignee.BindingID &&
		valueOf(r.PrincipalMemberID) == int64(c.Principal.MemberID) && valueOf(r.DelegationID) == t.delegationID(c)
}
