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
	if _, err = t.executionEvidence(cmd, "RECEIPT", cmd.ID, r); err != nil {
		return nil, err
	}
	if err = t.persistReceipt(cmd, next); err != nil {
		return nil, err
	}
	return t.receipt(), nil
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
	// 处理方明确未采用本身就是依赖受阻，但不构成永久终止事由。
	if t.closing.Cause == "" {
		t.closing.Cause = "PER_DEPENDENCY"
		t.closing.Basis = orgDigest(t.closing.Basis, t.closing.Cause, r)
	}
	p := t.closeReview("CHECK", "", cmd.ID)
	p.NewBlockID = cmd.ID
	return p, nil
}
