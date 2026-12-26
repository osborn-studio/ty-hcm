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
	p := t.reviewExecution("CHECK")
	p.Result = r
	next, err := flow.ResolvePersonnelExecution(t.current, p)
	if err != nil {
		return nil, err
	}
	if _, err = t.executionEvidence(cmd, "RECEIPT", cmd.ID, r); err != nil {
		return nil, err
	}
	if next.State == "APPLIED" {
		if err = t.registered.Seal(t.ctx, t.Tx); err != nil {
			return nil, err
		}
	}
	if err = t.saveEntry(cmd, next); err != nil {
		return nil, err
	}
	return t.receipt(), nil
}
