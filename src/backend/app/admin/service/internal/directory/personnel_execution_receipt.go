// 真实投递和原号查询使用同一回执校验，未核清前不释放来源或预留。
package directory

import (
	api "go-wind-admin/api/gen/go/hcm/service/v1"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/flow"
)

// reviewExecution 以实际锁内身份和冻结版本构造校验输入。
func (t *entryExecution) reviewExecution(action string) flow.PersonnelExecutionReview {
	v := t.registered
	ins := v.Instruction
	key := flow.PersonnelExecutionBasis{RevisionID: t.row.ID, ExecutionID: t.execution.ID, Generation: ins.Generation,
		BlockID: valueOf(ins.CurrentBlockID), Business: t.business(), State: t.current.State, InputDigest: ins.InputDigest,
		BasisDigest: ins.BasisDigest, Actor: v.Actor}
	key.Actor.PersonKey = t.partyRoot(key.Actor.PersonKey)
	cmd := flow.Command{Action: action, At: t.Now, ExpectedVersion: t.current.Version, Authorized: true}
	return flow.PersonnelExecutionReview{Current: key, Signed: key, Request: cmd, Approval: t.Value, EmployeeKey: t.partyRoot(v.Docket.SubjectKey)}
}

// registeredReceipt 只接受本指令本尝试的权威结果，成功后同事务写采用、状态、事实和事件。
func (t *entryExecution) registeredReceipt(cmd *ent.HcmCommand, mode string) (*api.PersonnelApprovalReceipt, error) {
	r, err := t.handleEntry(mode)
	if err != nil {
		return nil, err
	}
	p, err := t.receiptReview(cmd, r)
	if err != nil {
		return nil, err
	}
	next, err := flow.ResolvePersonnelExecution(t.current, p)
	if err != nil {
		return nil, err
	}
	// 回执证据和相应的生效、受阻处理在同一事务中保存。
	if err = t.receiptEvidence(cmd, r); err != nil {
		return nil, err
	}
	if err = t.persistReceipt(cmd, next); err != nil {
		return nil, err
	}
	return t.receipt(), nil
}

// receiptEvidence 每次核对的回执各留一份，同一命令再次核对时不覆盖上一份。
func (t *entryExecution) receiptEvidence(cmd *ent.HcmCommand, r flow.Receipt) error {
	edition, err := t.registered.ReceiptEdition(t.ctx, t.Tx, cmd.ID)
	if err != nil {
		return err
	}
	_, err = t.executionEvidence(cmd, "RECEIPT", edition, r)
	return err
}

// persistReceipt 回执、受阻指针、封代与业务事实按结果一次提交。
func (t *entryExecution) persistReceipt(cmd *ent.HcmCommand, next flow.Execution) error {
	if next.State == "BLOCKED" {
		if err := t.recordBlock(cmd, next); err != nil {
			return err
		}
	}
	if next.State == "APPLIED" {
		if err := t.registered.Seal(t.ctx, t.Tx); err != nil {
			return err
		}
	}
	return t.saveEntry(cmd, next)
}

// receiptReview 未生效回执须与全部旧尝试、当前阻碍和本次签署一起核查。
func (t *entryExecution) receiptReview(cmd *ent.HcmCommand, r flow.Receipt) (flow.PersonnelExecutionReview, error) {
	if r.Outcome != "NOT_APPLIED" {
		p := t.reviewExecution("CHECK")
		p.Result = r
		return p, nil
	}
	// 当前回执先参与旧尝试连续性核查，随后才落证据。
	t.closing.Last = r
	if err := t.registered.ReviewClosure(t.ctx, t.Tx, &t.closing); err != nil {
		return flow.PersonnelExecutionReview{}, err
	}
	if err := t.periods("RECEIPT"); err != nil {
		return flow.PersonnelExecutionReview{}, err
	}
	t.defaultCause(r)
	p := t.closeReview("CHECK", "", cmd.ID)
	p.NewBlockID = cmd.ID
	return p, nil
}

// defaultCause 确认没有生效、又没有查到具体阻碍时按依赖受阻登记，不构成永久终止事由。
func (t *entryExecution) defaultCause(proof any) {
	if t.closing.Cause != "" {
		return
	}
	t.closing.Cause = "PER_DEPENDENCY"
	t.closing.Basis = orgDigest(t.closing.Basis, t.closing.Cause, proof)
}
