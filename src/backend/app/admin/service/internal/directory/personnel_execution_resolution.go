// 决定只允许绑定当次执行版本、指令代和真实受阻依据，核实期间不占终止号。
package directory

import (
	api "go-wind-admin/api/gen/go/hcm/service/v1"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/flow"
	"go-wind-admin/app/admin/service/internal/per"
)

// staleClosure 版本过期的关闭确认只重查并保存失效结果，不签发或执行新决定。
func (t *entryExecution) staleClosure(q *api.PersonnelApprovalAction, req flow.Request) (*api.PersonnelApprovalReceipt, error) {
	if err := t.loadRegistered(q.Action); err != nil {
		return nil, err
	}
	if err := t.registered.ReviewClosure(t.ctx, t.Tx, &t.closing); err != nil {
		return nil, err
	}
	return t.rejectSignature(q, req)
}

// closureCommand 已生效、在途或原 claim 已关闭时，不能靠申请原因变更终态。
func (t *entryExecution) closureCommand(q *api.PersonnelApprovalAction, req flow.Request, write bool) (*api.PersonnelApprovalReceipt, error) {
	e, v := t.current, t.registered
	if e.State != "READY" && e.State != "BLOCKED" || !t.openClaim() {
		return nil, ErrConflict
	}
	if err := v.ReviewClosure(t.ctx, t.Tx, &t.closing); err != nil {
		return nil, err
	}
	c := &t.closing
	t.proof = orgDigest(t.Guard, e, q.Action, q.Reason, v.Actor, v.Instruction, v.Docket.Version, c.Basis, c.Parties, c.Waiting, c.Last)
	if write && t.proof != q.Proof {
		return t.rejectSignature(q, req)
	}
	if _, err := t.nextClosure(q, 1); err != nil {
		if write && (q.Action == "CONFIRM_CANCEL" || q.Action == "TERMINATE") {
			return t.rejectSignature(q, req)
		}
		return nil, err
	}
	if !write {
		out := t.receipt()
		out.Proof = t.proof
		return out, nil
	}
	return t.commitClosure(q, req)
}

// nextClosure 受阻、恢复与正常取消的资格互斥，未知先在原指令回查。
func (t *entryExecution) nextClosure(q *api.PersonnelApprovalAction, id int64) (flow.Execution, error) {
	e, c := t.current, &t.closing
	p := t.closeReview(q.Action, q.Reason, id)
	switch q.Action {
	case "BLOCK":
		// 首次受阻或仍有阻碍的重记；是否确属新阻碍由执行判定对照原证据摘要。
		if c.Cause == "" || e.State != "READY" && e.State != "BLOCKED" {
			return e, ErrConflict
		}
		p.NewBlockID, p.Basis = id, c.Basis
		if c.Block != nil {
			p.PriorBasis = c.Block.Digest
		}
	case "RESTORE":
		if c.Cause != "" || e.State != "BLOCKED" || c.Block == nil {
			return e, ErrConflict
		}
		return per.GateEntry(e, p.Request, t.gate)
	case "TERMINATE":
		if !t.checkedClosure() || c.Waiting != nil {
			return e, ErrConflict
		}
	default:
		return t.normalClose(q, p)
	}
	return flow.ResolvePersonnelExecution(e, p)
}

// normalClose 真未到与异动双人取消分别复核，离职不得借此终止。
func (t *entryExecution) normalClose(q *api.PersonnelApprovalAction, p flow.PersonnelExecutionReview) (flow.Execution, error) {
	c, e := &t.closing, t.current
	if e.State != "READY" || p.EmployeeKey == p.Current.Actor.PersonKey {
		return e, ErrConflict
	}
	if q.Action == "NO_SHOW" {
		p.NoShowVerified = c.Cause == "PER_BASIS_INVALID" && t.registered.Confirmation == nil && c.Waiting == nil && t.noArrival()
		return flow.ResolvePersonnelExecution(e, p)
	}
	if c.Cause != "" || t.business() != "MOVE" && t.business() != "TRANSFER" {
		return e, ErrConflict
	}
	if q.Action == "CANCEL" && c.Waiting == nil {
		return e, nil
	}
	d := c.Waiting
	if q.Action != "CONFIRM_CANCEL" || d == nil || valueOf(d.ExecutionVersion) != e.Version ||
		valueOf(d.InstructionGeneration) != p.Current.Generation || d.BasisDigest != c.Basis {
		return e, ErrConflict
	}
	return flow.ResolvePersonnelExecution(e, p)
}

// commitClosure 失效、受阻、提出与正式关闭一律有命令和事件。
func (t *entryExecution) commitClosure(q *api.PersonnelApprovalAction, req flow.Request) (*api.PersonnelApprovalReceipt, error) {
	cmd, err := t.closureRecord(req, q.Reason)
	if err != nil {
		return nil, err
	}
	next, err := t.nextClosure(q, cmd.ID)
	if err != nil {
		return nil, err
	}
	switch q.Action {
	case "BLOCK":
		err = t.recordBlock(cmd, next)
	case "RESTORE":
		err = t.registered.SetBlock(t.ctx, t.Tx, 0)
	case "CANCEL":
		err = t.newDecision(cmd, "CANCEL", "WAITING")
	default:
		err = t.finishClosure(cmd, next, q.Action)
	}
	if err != nil {
		return nil, err
	}
	if err = t.saveEntry(cmd, next); err != nil {
		return nil, err
	}
	return t.receipt(), nil
}

// finishClosure 只有终态可以封代。双人取消完成首人的原请求，其余追加本次决定。
func (t *entryExecution) finishClosure(cmd *ent.HcmCommand, next flow.Execution, action string) error {
	if next.State != "TERMINATED" {
		return ErrConflict
	}
	if action == "CONFIRM_CANCEL" {
		if err := t.confirmDecision(cmd); err != nil {
			return err
		}
	} else if err := t.newDecision(cmd, action, "COMPLETED"); err != nil {
		return err
	}
	if action == "NO_SHOW" {
		if err := t.recordNoShow(cmd); err != nil {
			return err
		}
	}
	if _, err := t.executionEvidence(cmd, "CLOSE", next.Version, next); err != nil {
		return err
	}
	return t.registered.Seal(t.ctx, t.Tx)
}
