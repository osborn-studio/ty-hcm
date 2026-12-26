// 已登记原单保留平台批准、执行和投递流程，只扩展人事查验及分代证据。
package directory

import (
	api "go-wind-admin/api/gen/go/hcm/service/v1"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/flow"
	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/app/admin/service/internal/perstore"
)

// instructApproved 只在原终审事务内追加第一代，不另建审批或执行。
func (t *approvalTicket) instructApproved() error {
	if t.owners == nil || t.Value.State != "APPROVED" || t.execution == nil {
		return nil
	}
	if t.row.BusinessDate == nil {
		return ErrConflict
	}
	r := perstore.ExecutionRecord{Docket: t.owners.docket, Row: t.execution}
	return r.OpenInstruction(t.ctx, t.Tx, *t.row.BusinessDate, t.approvedInstruction())
}

// approvedInstruction 对照批准行、业务、原执行与实际生效日，不把新经办当成原提交者。
func (t *approvalTicket) approvedInstruction() string {
	d, e := t.owners.docket, t.execution
	return orgDigest(d.RootCaseID, d.CaseID, d.Kind, d.SubjectKey, d.CompanyKey, d.OrgID, d.OtherOrgID,
		t.row.ID, t.Value.Frozen, e.ID, e.InstructionKey, e.HandlerCode, e.InputDigest, t.row.BusinessDate)
}

// registeredOperator 真实执行另验操作权，已办同键只回读原许可范围。
func (t *entryExecution) registeredOperator(action string) bool {
	state := t.current.State
	if state == "APPLIED" {
		state = "READY"
	}
	if state == "TERMINATED" {
		state = "READY"
		if action == "TERMINATE" {
			state = "BLOCKED"
		}
	}
	switch action {
	case "CANCEL":
		return t.permit(t.me, "cancel", "execute", state)
	case "CONFIRM_CANCEL":
		return t.permit(t.me, "cancel_confirm", "execute", state)
	case "NO_SHOW":
		return t.currentOwner() && t.permit(t.me, "entry", "submit", "DRAFT") || t.permit(t.me, "execute", "execute", state)
	case "TERMINATE":
		return t.permit(t.me, "terminate", "execute", state)
	case "DISPATCH", "CHECK", "RESTORE", "BLOCK":
		return t.permit(t.me, "execute", "execute", state)
	}
	return false
}

// loadRegistered 各事务分别装配当前代，审批内容只取真正冻结的修订。
func (t *entryExecution) loadRegistered(action string) error {
	d, err := t.docket()
	if err != nil {
		return err
	}
	if d == nil || t.row.BusinessDate == nil {
		return ErrConflict
	}
	v := &perstore.ExecutionRecord{Row: t.execution, Docket: d, Actor: workActor(t.me), At: t.Now}
	if err = v.ReadInstruction(t.ctx, t.Tx); err != nil {
		return err
	}
	t.registered = v
	if err = t.matchInstruction(); err != nil {
		return err
	}
	if err = t.inspectEntry(action); err != nil {
		return err
	}
	if err = t.confirmEntry(action); err != nil {
		return err
	}
	return t.periods(action)
}

// matchInstruction 原代须能从冻结原单还原，禁止用其他业务的处理方。
func (t *entryExecution) matchInstruction() error {
	v := t.registered.Instruction
	if v.AmendID != nil || v.Generation != 1 || v.BasisDigest != t.approvedInstruction() || !v.DueAt.Equal(t.current.DueAt) || !v.EffectiveDay.Equal(*t.row.BusinessDate) {
		return ErrConflict
	}
	if t.business() == "" || !t.matchesDocket(t.registered.Docket) {
		return ErrConflict
	}
	return nil
}

// changeRegistered 预览锁定实际确认、原批准和当前身份，确认时从主库重查。
func (t *entryExecution) changeRegistered(q *api.PersonnelApprovalAction, req flow.Request, write bool) (*api.PersonnelApprovalReceipt, error) {
	if err := t.loadRegistered(q.Action); err != nil {
		return nil, err
	}
	if q.Action != "DISPATCH" && q.Action != "CHECK" {
		return t.closureCommand(q, req, write)
	}
	next, err := t.registeredStep(q)
	if err != nil {
		return nil, err
	}
	r := t.registered
	proof := orgDigest(t.Guard, t.current, q.Action, q.Reason, r.Actor, r.Docket.Version, r.Instruction, r.Inspection, r.Confirmation, t.gate, t.facts, next)
	if !write {
		out := t.receipt()
		out.Proof = proof
		return out, nil
	}
	if proof != q.Proof {
		return nil, ErrConflict
	}
	return t.writeRegistered(q, req, next)
}

// registeredStep 未知只能核实原号，不允许再次执行或凭待核放弃。
func (t *entryExecution) registeredStep(q *api.PersonnelApprovalAction) (flow.Execution, error) {
	e := t.current
	if q.Action == "CHECK" && e.State == "CHECKING" && t.facts.Service {
		return e, nil
	}
	if q.Action != "DISPATCH" || e.State != "READY" || t.entryIssue() != "" || t.closing.Cause != "" {
		return e, ErrConflict
	}
	c := flow.Command{Action: q.Action, ExpectedVersion: e.Version, At: t.Now, Authorized: true}
	return per.GateEntry(e, c, t.gate)
}

// writeRegistered 先提交尝试与投递凭证，回查和重放均不得创建投递意图。
func (t *entryExecution) writeRegistered(q *api.PersonnelApprovalAction, req flow.Request, next flow.Execution) (*api.PersonnelApprovalReceipt, error) {
	cmd, err := t.workSession.record(req, t.revisionRef(), "ACCEPTED")
	if err != nil {
		return nil, err
	}
	if q.Action == "CHECK" {
		return t.registeredReceipt(cmd, "CHECK")
	}
	if err = t.expireCancellations(); err != nil {
		return nil, err
	}
	if _, err = t.executionEvidence(cmd, "ATTEMPT", int64(next.AttemptNo), next); err != nil {
		return nil, err
	}
	if err = t.saveEntry(cmd, next); err != nil {
		return nil, err
	}
	t.delivery = &entryDelivery{caseID: t.record.ID, command: cmd, state: next, processor: t.processor}
	return t.receipt(), nil
}

// executionEvidence 仅保存批准摘要、当次身份、关联确认和本次实际结果。
func (t *entryExecution) executionEvidence(cmd *ent.HcmCommand, kind string, edition int64, detail any) (*ent.HcmPerEvidence, error) {
	v := t.registered
	basis := map[string]any{"instruction": v.Instruction.ID, "generation": v.Instruction.Generation, "input": v.Instruction.InputDigest,
		"revision": t.row.ID, "version": t.current.Version, "state": t.current.State, "result": detail}
	if v.Inspection != nil {
		basis["inspection"] = v.Inspection.ID
	}
	if v.Confirmation != nil {
		basis["confirmation"] = v.Confirmation.ID
	}
	ev := perstore.ExecutionEvidence{Kind: kind, Edition: edition, Digest: orgDigest(basis), Basis: basis}
	return v.Evidence(t.ctx, t.Tx, cmd, ev)
}
