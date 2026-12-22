package directory

import (
	"context"
	"fmt"
	api "go-wind-admin/api/gen/go/hcm/service/v1"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmorgversion"
	"go-wind-admin/app/admin/service/internal/flow"
	"go-wind-admin/app/admin/service/internal/flowstore"
)

// eligible 每次执行前再次核实原经办人、原绑定、当前权限、材料与组织状态。
func (t *ticket) eligible() bool {
	v := t.Value
	m := t.team.Members[v.Owner.MemberID]
	if v.State != "APPROVED" || m == nil || workActor(m) != v.Owner || !t.canStart(m) || !t.allow(m, "submit") {
		return false
	}
	f, ok := t.material()
	if !ok || t.fileRef(f) != nil {
		return false
	}
	r := t.rule()
	return r != nil && v.Frozen.Digest == orgDigest(t.Form, t.Evidence, t.Scope, r.rule) && t.proposed()
}

// execute 明确持久化投递意图；派发前和执行前各核验一次。
func (t *ticket) execute(q *api.WorkAction, req flow.Request) (*api.WorkReceipt, bool, error) {
	p, _ := t.preview(q)
	if q.Proof != p.Proof {
		return nil, false, ErrConflict
	}
	e, err := flowstore.Read(t.execution, t.Value.Owner.PersonKey)
	if err != nil {
		return nil, false, err
	}
	ref := caseRef(t.row.CaseID)
	c, err := t.workSession.record(req, ref, "ACCEPTED")
	if err != nil {
		return nil, false, err
	}
	return t.executeCommand(q, e, c)
}

// nextExecution 结果不明时仅查询，恢复和终止不得与回查并行。
func (t *ticket) nextExecution(e flow.Execution, q *api.WorkAction, id int64) (flow.Execution, error) {
	if q.Action == "CHECK" {
		return t.reconcile(e, "NOT_APPLIED")
	}
	c := flow.Command{Action: q.Action, ExpectedVersion: q.ExecutionVersion, At: t.Now, InitiatorKey: e.InitiatorKey, Authorized: true, Eligible: t.eligible()}
	if q.Action == "TERMINATE" {
		if !t.ended || c.Eligible || !orgText(q.Reason) || !t.repairer() {
			return e, ErrForbidden
		}
		c.CommandID, c.Permanent, c.Reason, c.EvidenceRef = id, true, q.Reason, orgDigest(id, q.Reason, e.Identity)
	}
	next, err := flow.Execute(e, c)
	if err == nil && next.State == "BLOCKED" && next.TerminateCommandID > 0 {
		if err = t.persistExecution(next); err != nil {
			return e, err
		}
		return t.reconcile(next, "TERMINATED")
	}
	return next, err
}

// reconcile 本地写入、企业锁及回执原子提交。核对未落地后封存旧尝试，旧投递不再有效。
func (t *ticket) reconcile(e flow.Execution, absent string) (flow.Execution, error) {
	r := flow.Receipt{Identity: e.Identity, AttemptNo: e.AttemptNo}
	row, err := t.Tx.HcmOrgVersion.Query().Where(hcmorgversion.TenantID(int64(t.Actor.TenantID)), hcmorgversion.ApprovalID(e.Identity.InstructionKey)).Only(t.ctx)
	switch {
	case ent.IsNotFound(err):
		r.Outcome, r.Sealed, r.EvidenceRef = absent, true, orgDigest(e.Identity, e.AttemptNo, t.Guard, absent)
	case err != nil:
		return e, err
	case row.AppliedAt == nil:
		return e, ErrConflict
	default:
		r.Outcome, r.ReceiptKey, r.ResultRef = "APPLIED", row.ApprovalID, fmt.Sprintf("org:%d", row.OrgID)
	}
	return flow.ApplyReceipt(e, r)
}

// persistExecution 仅接受当前指令版本的一次条件写入。
func (t *ticket) persistExecution(next flow.Execution) error {
	in := flowstore.UpdateExecution{Before: t.execution, Next: next, At: t.Now}
	var err error
	t.execution, err = flowstore.Update(t.ctx, t.Tx, in)
	return err
}

// deliver 第二个事务与原受理隔离。发生未知错误时保留 CHECKING，不自动重发。
func (w Workflow) deliver(ctx context.Context, q *api.WorkAction, accepted *api.WorkReceipt) (*api.WorkReceipt, error) {
	var out *api.WorkReceipt
	err := w.run(ctx, false, true, func(x *workSession) error {
		t, _, err := x.find(accepted.CaseId, accepted.Revision)
		if err != nil {
			return err
		}
		if !t.current() || t.execution == nil || t.execution.State != "CHECKING" || t.execution.Version != q.ExecutionVersion+1 {
			return ErrConflict
		}
		if !t.owner() && !t.repairer() {
			return ErrForbidden
		}
		out, err = t.apply(q)
		return err
	})
	if err != nil {
		return accepted, nil
	}
	return out, nil
}

// apply 在同一事务内提交 Holo 组织变更、历史、授权收口及成功回执。
func (t *ticket) apply(q *api.WorkAction) (*api.WorkReceipt, error) {
	e, err := flowstore.Read(t.execution, t.Value.Owner.PersonKey)
	if err != nil {
		return nil, err
	}
	if t.eligible() {
		if err = t.applyOrg(e); err != nil {
			return nil, err
		}
	}
	next, err := t.reconcile(e, "NOT_APPLIED")
	if err != nil {
		return nil, err
	}
	if err = t.persistExecution(next); err != nil {
		return nil, err
	}
	return t.deliveryEvent(q, e)
}

// executeCommand 指令、请求结果和事件同时落库。
func (t *ticket) executeCommand(q *api.WorkAction, e flow.Execution, c *ent.HcmCommand) (*api.WorkReceipt, bool, error) {
	next, err := t.nextExecution(e, q, c.ID)
	if err != nil {
		return nil, false, err
	}
	if err = t.persistExecution(next); err != nil {
		return nil, false, err
	}
	if next.State != "CHECKING" {
		if q.Action == "CHECK" {
			if err = t.closeDispatch(e.Version); err != nil {
				return nil, false, err
			}
		}
		// 请求已获确定结果。执行是否受阻仍由执行记录与回执独立表示。
		if c, err = t.Tx.HcmCommand.UpdateOne(c).SetOutcome("COMPLETED").Save(t.ctx); err != nil {
			return nil, false, err
		}
	}
	return t.finish(c, q)
}

// deliveryEvent 投递结果与原受理请求保持同一追踪号。
func (t *ticket) deliveryEvent(q *api.WorkAction, e flow.Execution) (*api.WorkReceipt, error) {
	req := t.request(q.Action, q.RequestKey, caseRef(q.CaseId), q)
	c, err := t.prior(req)
	if err != nil || c == nil {
		return nil, ErrConflict
	}
	c, err = t.Tx.HcmCommand.UpdateOne(c).SetOutcome("COMPLETED").Save(t.ctx)
	if err != nil {
		return nil, err
	}
	out, _, err := t.finish(c, &api.WorkAction{Action: "RECEIPT", ExecutionVersion: e.Version})
	return out, err
}
