// 在当前离职安排上独立核实原绑定终结、未办理和全部旧尝试已封止。
package directory

import (
	"context"
	"strings"
	"time"

	api "go-wind-admin/api/gen/go/hcm/service/v1"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/flow"
	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/app/admin/service/internal/perstore"
)

// exitReplacementAction 两个动作均用原单版本、原执行版本和本次预览，拒绝任何附带业务改值。
func (w Workflow) exitReplacementAction(ctx context.Context, id int64, q *api.PersonnelApprovalAction, write bool) (*api.PersonnelApprovalReceipt, error) {
	if q.Reason != "" || q.ExecutionVersion == "" || q.ExpectedVersion == "" || q.RevisionNo == "" || q.Generation < 0 {
		return nil, ErrInvalid
	}
	if write && (!validKey(q.RequestId) || len(q.Proof) != 64) || !write && (q.Proof != "" || q.RequestId != "") {
		return nil, ErrInvalid
	}
	// 预览和写入都重验授权与原单版本。
	var out *api.PersonnelApprovalReceipt
	err := w.runPERAction(ctx, id, write, func(x *workSession) error {
		original, err := x.executionTicket(id)
		if err != nil {
			return err
		}
		if w.restrictLegacy(original.approvalTicket, q.Action) {
			return legacyDecision(original.replacementPermit(workActor(original.me), q.Action))
		}
		out, err = original.replacementCommand(q, write)
		return err
	})
	return out, err
}

// replacementPermit 独立动作在原门店、实际生效日期和执行节点验权，不能继承离职或终止权限。
func (t *entryExecution) replacementPermit(actor flow.Actor, action string) bool {
	m := t.team.Members[actor.MemberID]
	if t.owners == nil || t.owners.docket.Kind != "EXIT" || t.business() != "EXIT" || m == nil || workActor(m) != actor {
		return false
	}
	q := t.approvalRequest(m, "execute", "execute", t.registeredState(action))
	q.Action = strings.ToLower(action)
	q.Actor, q.Maker = t.partyRoot(m.Person), t.partyRoot(t.owners.docket.SubjectKey)
	if !t.storePermit(m, q, t.body.Store) || !t.exitSidePermit(m, q) {
		return false
	}
	// 审核其他参与者资格时不得覆盖实际查阅人的字段权限。
	if m == t.me {
		t.projectExitReason(q)
	}
	return true
}

// replacementCommand 重试先复验本次动作的身份和门店，再回读原命令。
func (t *entryExecution) replacementCommand(q *api.PersonnelApprovalAction, write bool) (*api.PersonnelApprovalReceipt, error) {
	if t.owners == nil || t.owners.docket.Kind != "EXIT" || t.business() != "EXIT" {
		return nil, ErrForbidden
	}
	req, err := t.approvalCommand(q)
	if err != nil {
		return nil, err
	}
	// 不把同一核实命令重放登记成新一轮独立核实。
	if write {
		out, err := t.replayReplacement(req)
		if err != nil || out != nil {
			return out, err
		}
	}
	if !t.validVersion(q) {
		return nil, ErrConflict
	}
	if q.Action == "EXIT_REPLACE" {
		return t.requestReplacement(q, req, write)
	}
	return t.verifyReplacement(q, req, write)
}

// replayReplacement 只有已登记的动作才可读回此前结果。
func (t *entryExecution) replayReplacement(req flow.Request) (*api.PersonnelApprovalReceipt, error) {
	old, err := t.prior(req)
	if err != nil || old == nil {
		return nil, err
	}
	if req.ActionCode == "PER_EXIT_REPLACE" {
		return t.repeatReplacement(old)
	}
	return t.repeatVerification(old)
}

// exitVerification 只接受当前安排、原冻结内容、原指令代次和正式失权依据完全相同的核实。
type exitVerification struct {
	Last       string `json:"last"`       // 核实当时的实际最后工作日。
	State      string `json:"state"`      // 本次核实看到的原执行状态。
	Issue      string `json:"issue"`      // 原执行公开的受阻码。
	Revision   int64  `json:"revision"`   // 现行修订。
	Execution  int64  `json:"execution"`  // 原执行号。
	Version    int64  `json:"version"`    // 执行版本。
	Generation int64  `json:"generation"` // 指令代次。
	Epoch      int64  `json:"epoch"`      // 截止代次。
	Cut        int64  `json:"cut"`        // 唯一安排。
	Binding    int64  `json:"binding"`    // 原提交绑定。
	Loss       string `json:"loss"`       // 原绑定结束凭据摘要。
	Basis      string `json:"basis"`      // 实际内容、工作及末次尝试的复查摘要。
}

// replacementCheck 同一锁内装配原单、指令与当前安排。
type replacementCheck struct {
	principal       string                 // 终审实际委托人。
	*entryExecution                        // 原提交与批准。
	locked          *perstore.LockedExit   // 本次实际工作与原批准。
	except          int64                  // 仅重验本申请时排除自身。
	cut             *ent.HcmPerExitCurrent // 原安排。
	verified        exitVerification       // 服务器重算的核实依据。
}

// replacementBasis 先取原工作锁，后续批准只允许排除当前正在审批的这份申请。
func (t *entryExecution) replacementBasis(except int64, action string) (*replacementCheck, error) {
	if t.owners == nil || t.body.Term == nil || t.body.Term.Axis != "EXIT" || !t.openClaim() {
		return nil, ErrConflict
	}
	d := t.owners.docket
	cut, busy, err := perstore.LoadExitInterlock(t.ctx, t.Tx, d, except)
	if err != nil {
		return nil, err
	}
	if cut == nil || cut.State != "PENDING" || busy != (per.ExitInterlock{}) || cut.SubmitBindingID != t.Value.Owner.BindingID {
		return nil, ErrConflict
	}
	return t.lockReplacement(cut, except, action)
}

// lockReplacement 终审由本次证据还原核实人与送审人的资格，本人签署时先核当日动作。
func (t *entryExecution) lockReplacement(cut *ent.HcmPerExitCurrent, except int64, action string) (*replacementCheck, error) {
	d := t.owners.docket
	t.useExitDate(cut)
	if except == 0 && !t.replacementPermit(workActor(t.me), action) {
		return nil, ErrForbidden
	}
	// 审批事务已由 runPERAction 取得统一锁，只复用 LockExit 的锁后核对。
	page := perstore.ExitPage{ID: cut.ID, Version: cut.Version, Epoch: cut.CutoffEpoch, State: cut.State}
	locked, err := page.Load(t.ctx, t.Tx, d)
	if err != nil {
		return nil, err
	}
	check := &replacementCheck{entryExecution: t, cut: cut, locked: locked, except: except}
	return check, check.readLoss()
}

// readLoss 暂时停用、一般撤权、尚能恢复的换绑都不足以认定原绑定永久终结。
func (v *replacementCheck) readLoss() error {
	if !v.locked.RequiresExit(v.body.Term.Job) {
		return ErrConflict
	}
	a := v.Value.Owner
	b, err := v.Tx.HcmPersonBinding.Get(v.ctx, a.BindingID)
	if err != nil {
		return err
	}
	// 必须由原成员、账号和绑定历史共同证明永久失权。
	if _, err = v.handlerCause(a, b); err != nil {
		return err
	}
	// 同一原段的正式结束与成员停用、雇佣结束各自独立。
	v.bindingEnd = v.endedBinding(b)
	if v.bindingEnd == "" {
		return ErrConflict
	}
	return v.readOriginal()
}

// readOriginal 每次重读封止凭据、采用事实和待决事项，不能用零尝试推定未办。
func (v *replacementCheck) readOriginal() error {
	if _, err := v.exitCutProof(v.cut); err != nil {
		return err
	}
	if err := v.readRegistered(); err != nil {
		return err
	}
	v.closing.ReplacementRevision = v.except
	if err := v.registered.ReviewClosure(v.ctx, v.Tx, &v.closing); err != nil {
		return err
	}
	if v.closing.Waiting != nil {
		return ErrConflict
	}
	// 最终核实摘要只从服务器读取。
	i, c := v.registered.Instruction, v.cut
	v.verified = exitVerification{Last: c.LastDay.Format(time.DateOnly), State: v.execution.State, Issue: valueOf(v.execution.IssueCode), Revision: c.RevisionID, Execution: v.execution.ID, Version: v.current.Version, Generation: i.Generation,
		Epoch: c.CutoffEpoch, Cut: c.ID, Binding: c.SubmitBindingID, Loss: v.bindingEnd,
		Basis: orgDigest(c.EmploymentID, c.ApprovalID, c.LastDay, v.Value.Frozen, i.BasisDigest, i.CurrentBlockID, v.closing.Last, v.current.Identity)}
	return nil
}

// originalProof 核对受阻证明、实际工作及本代全部尝试。
func (v *replacementCheck) originalProof() flow.ExitExecutionProof {
	i := v.registered.Instruction
	return flow.ExitExecutionProof{Business: "EXIT", RevisionID: v.row.ID, ExecutionID: v.execution.ID, Generation: i.Generation, BlockID: valueOf(i.CurrentBlockID),
		BasisDigest: i.BasisDigest, Original: v.current, Result: v.closing.Last, ClosedThrough: v.current.AttemptNo, Unapplied: true}
}

// verifyReplacement 只记录独立核实，不能在此步切换原安排或占用在办。
func (t *entryExecution) verifyReplacement(q *api.PersonnelApprovalAction, req flow.Request, write bool) (*api.PersonnelApprovalReceipt, error) {
	v, err := t.replacementBasis(0, q.Action)
	if err != nil {
		return nil, err
	}
	m := workActor(t.me)
	if m.MemberID == t.Value.Owner.MemberID || t.owners.excluded(m.PersonKey, t.aliases) || !v.originalProof().CheckedBy(v.registered.Docket.SubjectKey, m, "") {
		return nil, ErrForbidden
	}
	// 预览签名绑定当前原提交人及其真实失权版本。
	t.proof = orgDigest(t.Guard, q.Action, m, v.verified)
	if !write {
		return v.replacementReceipt(t.previewReceipt()), nil
	}
	if q.Proof != t.proof {
		return nil, ErrConflict
	}
	return v.replacementReceipt(t.receipt()), v.recordVerification(req)
}

// recordVerification 证据、核实参与人及命令事件同事务提交，不改原单版本。
func (v *replacementCheck) recordVerification(req flow.Request) error {
	cmd, err := v.workSession.record(req, v.revisionRef(), "COMPLETED")
	if err != nil {
		return err
	}
	ev := perstore.ExecutionEvidence{Kind: "EXIT_VERIFY", Edition: cmd.ID, Digest: orgDigest(v.verified), Basis: v.verified}
	if _, err = v.registered.Evidence(v.ctx, v.Tx, cmd, ev); err != nil {
		return err
	}
	part := perstore.DocketParticipant{Docket: v.registered.Docket, Actor: v.registered.Actor, Role: "REVIEW", CommandID: cmd.ID}
	if err = part.Add(v.ctx, v.Tx); err != nil {
		return err
	}
	_, err = v.log(cmd, caseRef(v.record.ID), workLog{Revision: v.Value.Number, Receipt: "VERIFIED", ReasonDigest: ev.Digest})
	return err
}
