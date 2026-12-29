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
	if err := t.signClosure(q); err != nil {
		return nil, err
	}
	// 实际确认时签署或独立处置资格已失效的，按旧决定留痕。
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
		// 预览只返回核实摘要，不登记受阻或关闭决定。
		out := t.receipt()
		out.Proof = t.proof
		return out, nil
	}
	return t.commitClosure(q, req)
}

// signClosure 同一锁内复查未关闭的受理和旧尝试，签署只绑定本次核实的依据。
func (t *entryExecution) signClosure(q *api.PersonnelApprovalAction) error {
	e, v := t.current, t.registered
	if e.State != "READY" && e.State != "BLOCKED" || !t.openClaim() {
		return ErrConflict
	}
	if err := t.stopPrecheck(q.Action); err != nil {
		return err
	}
	if err := v.ReviewClosure(t.ctx, t.Tx, &t.closing); err != nil {
		return err
	}
	// 签署同时绑定处置人、当前指令和双人取消首签。
	c := &t.closing
	t.proof = orgDigest(t.Guard, e, q.Action, q.Reason, v.Actor, v.Instruction, v.Docket.Version, c.Basis, c.Parties, c.Waiting, c.Last)
	return t.signEntryDecision(q.Action)
}

// signEntryDecision 恢复核对失效的查验，终止还需按原单核对交接和出勤。
func (t *entryExecution) signEntryDecision(action string) error {
	if action == "RESTORE" {
		return t.signRecheck()
	}
	if action == "TERMINATE" && t.body.Issued != nil {
		if err := t.readStop(); err != nil {
			return err
		}
		t.proof = orgDigest(t.proof, t.stop, t.Actor.Epoch)
	}
	return nil
}

// nextClosure 受阻、恢复与正常取消的资格互斥，未知先在原指令回查。
func (t *entryExecution) nextClosure(q *api.PersonnelApprovalAction, id int64) (flow.Execution, error) {
	e, c := t.current, &t.closing
	p := t.closeReview(q.Action, q.Reason, id)
	switch q.Action {
	case "BLOCK":
		return t.resolveBlock(p, id)
	case "RESTORE":
		// 实到日恢复只开放重验，仍不能按原计划派发。
		gate, visit := t.restoreVisit()
		if c.Cause != "" && !visit || e.State != "BLOCKED" || c.Block == nil {
			return e, ErrConflict
		}
		return per.GateEntry(e, p.Request, gate)
	// 已受阻的正式单另核实到和未结出勤。
	case "TERMINATE":
		return t.terminateClosure(p)
	default:
		return t.normalClose(q, p)
	}
}

// terminateClosure 当前仍受阻、全部旧尝试已关闭且无其他取消签署才可独立终止。
func (t *entryExecution) terminateClosure(p flow.PersonnelExecutionReview) (flow.Execution, error) {
	if !t.checkedClosure() || t.closing.Waiting != nil {
		return t.current, ErrConflict
	}
	if t.body.Issued != nil {
		if err := t.reviewStop(p); err != nil {
			return t.current, err
		}
	}
	return flow.ResolvePersonnelExecution(t.current, p)
}

// resolveBlock 首次登记和重记均须有实质阻碍，重记由执行判定对照原证据摘要。
func (t *entryExecution) resolveBlock(p flow.PersonnelExecutionReview, id int64) (flow.Execution, error) {
	e, c := t.current, &t.closing
	if c.Cause == "" || e.State != "READY" && e.State != "BLOCKED" {
		return e, ErrConflict
	}
	// 重记保留原证据，签署只采用本次锁内核实的依据。
	p.NewBlockID, p.Basis = id, c.Basis
	if c.Block != nil {
		p.PriorBasis = c.Block.Digest
	}
	return flow.ResolvePersonnelExecution(e, p)
}

// normalClose 真未到与异动双人取消分别复核，离职不得借此终止。
func (t *entryExecution) normalClose(q *api.PersonnelApprovalAction, p flow.PersonnelExecutionReview) (flow.Execution, error) {
	e := t.current
	if e.State != "READY" || p.EmployeeKey == p.Current.Actor.PersonKey {
		return e, ErrConflict
	}
	if q.Action == "NO_SHOW" {
		if err := t.noArrival(q.Reason); err != nil {
			return e, err
		}
		p.NoShowVerified = true
		return flow.ResolvePersonnelExecution(e, p)
	}
	return t.cancelClosure(q.Action, p)
}

// cancelClosure 只接受异动及调动的双人取消，第二次确认必须匹配首签版本。
func (t *entryExecution) cancelClosure(action string, p flow.PersonnelExecutionReview) (flow.Execution, error) {
	c, e := &t.closing, t.current
	if c.Cause != "" || t.business() != "MOVE" && t.business() != "TRANSFER" {
		return e, ErrConflict
	}
	if action == "CANCEL" && c.Waiting == nil {
		return e, nil
	}
	// 核对首签后是否已有新的执行、指令代或核准版本。
	d := c.Waiting
	if action != "CONFIRM_CANCEL" || d == nil || valueOf(d.ExecutionVersion) != e.Version ||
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
	// 先落处置证据，成功后再切换执行版本。
	if err = t.writeClosure(cmd, next, q.Action); err != nil {
		return nil, err
	}
	if err = t.saveEntry(cmd, next); err != nil {
		return nil, err
	}
	return t.receipt(), nil
}

// writeClosure 受阻、恢复和初次取消只更新各自状态，已完成的处置才封代。
func (t *entryExecution) writeClosure(cmd *ent.HcmCommand, next flow.Execution, action string) error {
	switch action {
	case "BLOCK":
		return t.recordBlock(cmd, next)
	case "RESTORE":
		return t.restoreCheck(cmd)
	case "CANCEL":
		return t.newDecision(cmd, "CANCEL", "WAITING")
	default:
		return t.finishClosure(cmd, next, action)
	}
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
	// 只有未到决定需要另外留下不可变的到岗事实。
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
