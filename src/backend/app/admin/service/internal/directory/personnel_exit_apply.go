// 离职关联批准、采用与原截止换代在同一事务提交。
package directory

import (
	"fmt"
	"go-wind-admin/app/admin/service/internal/data/ent"
	d "go-wind-admin/app/admin/service/internal/data/ent/hcmperdelivery"
	c "go-wind-admin/app/admin/service/internal/data/ent/hcmperexitcurrent"
	"go-wind-admin/app/admin/service/internal/flow"
	"go-wind-admin/app/admin/service/internal/perstore"
	"time"
)

// reviewExitLink 关联单按冻结的原修订和本人重取在办，普通送审不能重用旧申请。
func (t *approvalTicket) reviewExitLink(action string) error {
	l, d := t.body.ExitLink, t.owners.docket
	if d.Kind != l.Action || valueOf(d.ParentRevisionID) != l.Source.RevisionID || valueOf(t.record.CorrectionOfID) != l.Original || action == "SUBMIT" || action == "REVISE" {
		return ErrConflict
	}
	if action != "APPROVE" {
		return nil
	}
	if err := t.loadExitLink(); err != nil {
		return err
	}
	return t.exitReview.reviewProposal(t)
}

// loadExitLink 仅沿受理时冻结的指针取原单，补核与批准采用同一套归属检查。
func (t *approvalTicket) loadExitLink() error {
	l, d := t.body.ExitLink, t.owners.docket
	if d.Kind != l.Action || valueOf(d.ParentRevisionID) != l.Source.RevisionID || valueOf(t.record.CorrectionOfID) != l.Original {
		return ErrConflict
	}

	v, err := t.originalExit(l.Original)
	if err != nil {
		return err
	}
	if err = v.lockExit(t.row.ID); err != nil {
		return err
	}
	if v.job.ID != valueOf(d.EmploymentID) || v.job.PersonID != valueOf(d.PersonID) || v.owners.docket.RootCaseID != d.RootCaseID {
		return ErrConflict
	}
	// 每次签署都复核当前绑定，获批前再读一次。
	v.link = *l
	t.exitReview = v
	return nil
}

// finishExitLink 退回与撤回只结束关联单，不重开或改写原单。
func (t *approvalTicket) finishExitLink(cmd *ent.HcmCommand) error {
	if t.Value.State != "APPROVED" {
		return t.moveDocket(t.owners.docket, t.Value.State)
	}
	v := t.exitReview
	// 冻结的原单只供本事务重读。
	if v == nil || t.execution == nil {
		return ErrConflict
	}
	if err := v.lockExit(t.row.ID); err != nil {
		return err
	}
	if err := v.reviewProposal(t); err != nil {
		return err
	}
	return v.applyExitLink(t, cmd)
}

// applyExitLink 仅在正式办理时使未送审的旧核查失效。
func (v *exitReview) applyExitLink(t *approvalTicket, cmd *ent.HcmCommand) error {
	if v.recovery != nil {
		facts := *v.recovery
		facts.At = v.Now
		if err := facts.InvalidateEntries(v.ctx, v.Tx, v.cut.TenantID, orgDigest(cmd.ID, v.cut.ID, facts.Entries)); err != nil {
			return err
		}
	}
	// 已确认后的更正不走未确认改期路径。
	if v.restore != nil {
		return v.applyRestore(t, cmd)
	}
	if err := t.applyLinked(cmd); err != nil {
		return err
	}
	return v.replaceCut(cmd, t)
}

// applyLinked 生成并在本地办理关联指令。
func (t *approvalTicket) applyLinked(cmd *ent.HcmCommand) error {
	if err := t.instructApproved(); err != nil {
		return err
	}
	// 原审批指令不能替代本次独立的受理和执行凭据。
	e, err := t.readExecution()
	if err != nil {
		return err
	}
	if err = e.readRegistered(); err != nil {
		return err
	}
	if t.exitReview.restore != nil {
		t.exitReview.restore.record = e.registered
	}
	return e.localExitResult(cmd, e.current.DueAt)
}

// localExitResult 原子本地办理。尝试、成功回执和采用事实均能按原指令回查。
func (t *entryExecution) localExitResult(cmd *ent.HcmCommand, due time.Time) error {
	e := t.current
	e.DueAt = due
	next, err := flow.Execute(e, flow.Command{Action: "DISPATCH", ExpectedVersion: e.Version, At: t.Now, Authorized: true, Eligible: true, InitiatorKey: e.InitiatorKey})
	if err != nil {
		return err
	}
	// 只按现行截止判断是否到期，原指令的冻结时间保持不变。
	next.DueAt = t.current.DueAt
	if _, err = t.executionEvidence(cmd, "ATTEMPT", int64(next.AttemptNo), next); err != nil {
		return err
	}
	if err = t.persistExecution(next); err != nil {
		return err
	}
	// 同事务的本地结果不发外部指令。
	t.current = next
	r := flow.Receipt{Identity: e.Identity, AttemptNo: next.AttemptNo, Outcome: "APPLIED", ReceiptKey: orgDigest(cmd.ID, e.Identity), ResultRef: t.revisionRef()}
	return t.applyLocal(cmd, r)
}

// applyLocal 同单封存执行和来源。
func (t *entryExecution) applyLocal(cmd *ent.HcmCommand, r flow.Receipt) error {
	done, err := flow.ApplyReceipt(t.current, r)
	if err != nil {
		return err
	}
	if _, err = t.executionEvidence(cmd, "RECEIPT", cmd.ID, r); err != nil {
		return err
	}
	if err = t.registered.Seal(t.ctx, t.Tx); err != nil {
		return err
	}
	// 只有已采用的指令才结束登记。
	if err = t.entryEffects(cmd, done); err != nil {
		return err
	}
	return t.persistExecution(done)
}

// replaceCut 撤销未投递的旧意图，已停权的历史凭据保留，不恢复授权。
func (v *exitReview) replaceCut(cmd *ent.HcmCommand, t *approvalTicket) error {
	old := v.cut
	if old.CutAt == nil {
		n, err := v.Tx.HcmPerDelivery.Update().Where(d.TenantID(old.TenantID), d.BookID(old.BookID), d.RevisionID(old.RevisionID), d.Kind("EXIT_CUT"),
			d.InstructionKey(*old.CutKey), d.State("PENDING"), d.Attempt(0)).SetState("CANCELLED").SetUpdatedAt(v.Now).AddVersion(1).Save(v.ctx)
		if err != nil {
			return err
		}
		if n != 1 {
			return ErrConflict
		}
	}
	// 同步保留旧代引用和本次核准记录。
	chosen := t.pool.chosen
	basis := map[string]any{"prior": old, "link": v.link, "approval": t.row.ID, "includesRecovery": v.recovery != nil, "facts": v.recovery, "submitter": v.applicant, "approver": chosen.Candidate.Assignee, "scope": v.Guard,
		"principal": chosen.Candidate.Principal, "source": chosen.Key, "authority": orgDigest(chosen.Basis, chosen.Pair, v.Guard, v.checkedID, v.recovery)}
	ev := perstore.ExecutionEvidence{Kind: "EXIT_CHANGE", Edition: cmd.ID, Digest: orgDigest(basis), Basis: basis}
	if _, err := v.registered.Evidence(v.ctx, v.Tx, cmd, ev); err != nil {
		return err
	}
	return v.updateCut(cmd, t.row.ID)
}

// updateCut 当前指针按旧版本和旧截止代同时比较，只有新截止需要新意图。
func (v *exitReview) updateCut(cmd *ent.HcmCommand, approval int64) error {
	old := v.cut
	u := v.Tx.HcmPerExitCurrent.UpdateOne(old).Where(c.Version(old.Version), c.CutoffEpoch(old.CutoffEpoch), c.State("PENDING"), c.ClosedAtIsNil()).
		SetUpdatedAt(v.Now).AddVersion(1).SetApprovalID(approval)
	if v.link.Action == "CANCEL_EXIT" {
		if err := u.SetState("CANCELLED").SetClosedAt(v.Now).Exec(v.ctx); err != nil {
			return err
		}
		return v.cancelOriginal(cmd)
	}
	return v.newCut(cmd, u)
}

// newCut 根据当地日生成新的次日零点。
func (v *exitReview) newCut(cmd *ent.HcmCommand, u *ent.HcmPerExitCurrentUpdateOne) error {
	old := v.cut
	a := v.arrangement()
	a.LastDay = v.link.Last
	status, err := a.At(v.Now)
	if err != nil {
		return err
	}
	last, err := time.Parse(time.DateOnly, a.LastDay)
	if err != nil {
		return err
	}
	// 旧代投递的迟到结果不能匹配新键。
	key := fmt.Sprintf("EXIT-%d-%d-%d", old.EmploymentID, old.RevisionID, old.CutoffEpoch+1)
	cut, err := u.SetLastDay(last).SetCutKey(key).ClearCutAt().AddCutoffEpoch(1).Save(v.ctx)
	if err != nil {
		return err
	}
	return v.enqueueExitCut(cmd, cut, status.Cutoff)
}

// cancelOriginal 取消独立核准后才允许关闭尚未执行的原单和其来源占用。
func (v *exitReview) cancelOriginal(cmd *ent.HcmCommand) error {
	p := v.closeReview("CANCEL_EXIT", v.link.Reason, cmd.ID)
	p.ExitCancellationApplied = true
	next, err := flow.ResolvePersonnelExecution(v.current, p)
	if err != nil {
		return err
	}
	if err = v.registered.Seal(v.ctx, v.Tx); err != nil {
		return err
	}
	// 原有任职和实占均不受取消影响。
	if err = v.completeDocket(cmd, next); err != nil {
		return err
	}
	if err = v.closeClaim("RELEASED"); err != nil {
		return err
	}
	return v.persistExecution(next)
}
