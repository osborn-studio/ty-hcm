// 原请求结果查询只读受理命令，不验证重发载荷，也绝不执行原命令。
package directory

import (
	"context"
	"encoding/json"
	"fmt"
	api "go-wind-admin/api/gen/go/hcm/service/v1"
	"go-wind-admin/app/admin/service/internal/data/ent"
	c "go-wind-admin/app/admin/service/internal/data/ent/hcmcommand"
	r "go-wind-admin/app/admin/service/internal/data/ent/hcmrevision"
	"go-wind-admin/app/admin/service/internal/roles"
	"google.golang.org/protobuf/proto"
	"slices"
)

// blockedResult 只在预览入口接受三个定位值，拒绝夹带新动作参数。
func (w Workflow) blockedResult(ctx context.Context, id int64, q *api.PersonnelApprovalAction, write bool) (*api.PersonnelApprovalReceipt, error) {
	want := &api.PersonnelApprovalAction{CaseId: q.CaseId, RequestId: q.RequestId, Action: q.Action, ResultOnly: true}
	if write || !validKey(q.RequestId) || !proto.Equal(want, q) || !resultAction(q.Action) {
		return nil, ErrInvalid
	}
	// 通过人员原单事务回查。
	var out *api.PersonnelApprovalReceipt
	err := w.runPERAction(ctx, id, false, func(x *workSession) error {
		t, err := x.oneDateApproval(id)
		if err != nil {
			return err
		}
		out, err = t.resultByKey(q)
		return err
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

// resultAction 只开放既有审批及执行动作。
func resultAction(action string) bool {
	return slices.Contains([]string{"SUBMIT", "WITHDRAW", "APPROVE", "RETURN", "SUSPEND", "REASSIGN", "EXCEPTION_RETURN", "DISPATCH", "BLOCK", "CANCEL", "CONFIRM_CANCEL", "TERMINATE", "CHECK", "RESTORE"}, action)
}

// resultByKey 以账号、成员、绑定、账套、单号和原动作共同定位。
func (t *approvalTicket) resultByKey(q *api.PersonnelApprovalAction) (*api.PersonnelApprovalReceipt, error) {
	if t.me == nil || t.owners == nil || t.entryStore(t.body.Object) != t.body.Store {
		return nil, ErrForbidden
	}
	cmd, err := t.findResult(q)
	if err != nil {
		return nil, err
	}
	if err = t.resultAuthority(cmd, q.Action); err != nil {
		return nil, err
	}
	out := t.receipt()
	return &api.PersonnelApprovalReceipt{CaseId: q.CaseId, State: out.State, RevisionId: out.RevisionId, RevisionNo: out.RevisionNo, Version: out.Version, Generation: out.Generation,
		Execution: out.Execution, ExecutionVersion: out.ExecutionVersion, Issue: out.Issue, ResultAction: &q.Action}, nil
}

// findResult 原账号、成员及绑定须全部匹配。
func (t *approvalTicket) findResult(q *api.PersonnelApprovalAction) (*ent.HcmCommand, error) {
	key := t.personnelActor(t.me.BindingID)
	cmd, err := t.Tx.HcmCommand.Query().Where(c.TenantID(t.row.TenantID), c.BookID(t.row.BookID), c.ActionCode("PER_"+q.Action), c.RequestKey(q.RequestId), c.ObjectKey(caseRef(t.record.ID)),
		c.Or(c.ActorKey(key), c.ActorKeyHasPrefix(key+":pool:"), c.ActorKeyHasPrefix(key+":d:"))).Only(t.ctx)
	// 同号多来源不能猜测胜者。
	if ent.IsNotFound(err) {
		return nil, t.absentResult(q.Action)
	}
	if ent.IsNotSingular(err) {
		return nil, ErrConflict
	}
	if err != nil {
		return nil, err
	}
	return cmd, nil
}

// absentResult 没有本单对应权限的调用方不能探测原请求是否存在。
func (t *approvalTicket) absentResult(action string) error {
	if t.row.FlowRuleID != nil && t.selectRule() != nil {
		return ErrForbidden
	}
	if t.resolverPermit(action) || t.canAct(action) {
		return roles.ErrNotFound
	}
	// 执行原号沿用实际动作权限。
	if t.execution != nil {
		e, err := t.readExecution()
		if err != nil {
			return err
		}
		if e.entryOperator(action) {
			return roles.ErrNotFound
		}
	}
	return ErrForbidden
}

// resolverPermit 原步骤关闭后仍按相应节点和本人现时处置资格核准。
func (t *approvalTicket) resolverPermit(action string) bool {
	if !poolRecovery(action) && action != "EXCEPTION_RETURN" || !t.independentHandler(workActor(t.me)) || t.owners.excluded(t.me.Person, t.aliases) {
		return false
	}
	for _, task := range t.tasks {
		if action == "EXCEPTION_RETURN" && t.permit(t.me, "exception_return", task.NodeCode, "BLOCKED") {
			return true
		}
		if poolRecovery(action) && (t.permit(t.me, "recover", task.NodeCode, "PENDING") || t.permit(t.me, "recover", task.NodeCode, "BLOCKED")) {
			return true
		}
	}
	return false
}

// resultAuthority 审批退回后按原命令对应修订重验，不把新稿经办资格当作原处置资格。
func (t *approvalTicket) resultAuthority(cmd *ent.HcmCommand, action string) error {
	if cmd.ResultRef == t.revisionRef() {
		e, err := t.readExecution()
		if err != nil {
			return err
		}
		if !e.entryOperator(action) {
			return ErrForbidden
		}
		return e.checkClosureReplay(cmd)
	}
	return t.readApprovalResult(cmd, action)
}

// readApprovalResult 对原退回件重新装配当时使用的审批步骤。
func (t *approvalTicket) readApprovalResult(cmd *ent.HcmCommand, action string) error {
	// 回查已退回的原修订。
	if cmd.ResultRef != fmt.Sprint(t.row.ID) {
		row, err := t.Tx.HcmRevision.Query().Where(r.CaseID(t.record.ID), r.TenantID(t.row.TenantID), r.BookID(t.row.BookID), r.ID(valueOf(t.row.PreviousID))).Only(t.ctx)
		if err != nil || fmt.Sprint(row.ID) != cmd.ResultRef {
			return ErrConflict
		}
		old, err := t.pastDocket(row)
		if err != nil {
			return err
		}
		return old.approvalResult(cmd, action)
	}
	// 当前修订直接按本步规则复核。
	if err := t.selectRule(); err != nil {
		return err
	}
	return t.approvalResult(cmd, action)
}

// approvalResult 不以审批权代替独立处置权，也不以原命令代替现时授权。
func (t *approvalTicket) approvalResult(cmd *ent.HcmCommand, action string) error {
	if cmd.Outcome != "COMPLETED" {
		return ErrConflict
	}
	if t.resolverPermit(action) {
		return nil
	}
	if action == "SUBMIT" && t.currentOwner() && t.canAct("SUBMIT") {
		return nil
	}
	if action == "WITHDRAW" {
		return t.priorAuthority(&api.PersonnelApprovalAction{Action: action})
	}
	return t.winnerResult(cmd, action)
}

// winnerResult 当且仅当同一自然人仍有原来源时回读。
func (t *approvalTicket) winnerResult(cmd *ent.HcmCommand, action string) error {
	if t.pool == nil || action != "RETURN" && action != "APPROVE" {
		return ErrForbidden
	}
	key := t.personnelActor(t.me.BindingID)
	// 同一审批人有多个来源时，只认原池中的胜者。
	for _, task := range t.tasks {
		var res poolResult
		if json.Unmarshal(task.Resolution, &res) != nil || cmd.ActorKey != fmt.Sprintf("%s:pool:%d", key, res.Pool) {
			continue
		}
		if t.recheckWinner(task, res.Pool, action) {
			return nil
		}
	}
	return ErrForbidden
}
