// 更正办理与另立批准、原岗补额及当前截止一起提交。
package directory

import (
	"go-wind-admin/app/admin/service/internal/data/ent"
	b "go-wind-admin/app/admin/service/internal/data/ent/hcmperbasis"
	j "go-wind-admin/app/admin/service/internal/data/ent/hcmperemployment"
	c "go-wind-admin/app/admin/service/internal/data/ent/hcmperexitcurrent"
	i "go-wind-admin/app/admin/service/internal/data/ent/hcmperidentifier"
	s "go-wind-admin/app/admin/service/internal/data/ent/hcmpersegment"
	u "go-wind-admin/app/admin/service/internal/data/ent/hcmperstaffuse"
	m "go-wind-admin/app/admin/service/internal/data/ent/hcmperterm"
	"go-wind-admin/app/admin/service/internal/perstore"
)

// applyRestore 本次执行与新修订均以真实受理号校验。任何一步受阻，事务全部回滚。
func (v *exitReview) applyRestore(t *approvalTicket, cmd *ent.HcmCommand) error {
	x := v.restore
	e, err := t.readExecution()
	if err != nil {
		return err
	}
	x.check.Change = perstore.ExitIssue{Revision: t.row, Row: t.execution, Value: e.current}
	var n *approvalTicket
	if x.Active && !v.link.Revoke {
		n, err = v.pendingApproval(t)
		if err != nil {
			return err
		}
	}
	// 最终判定引用同一事务中已分配的真实指令。
	mode, err := v.locked.Correction(x.check, "EXECUTE")
	if err != nil {
		return err
	}
	return v.commitRestore(t, n, cmd, mode)
}

// commitRestore 先采用本次实际指令，再一起变更主岗和有效截止。
func (v *exitReview) commitRestore(t, n *approvalTicket, cmd *ent.HcmCommand, mode string) error {
	if err := t.applyLinked(cmd); err != nil {
		return err
	}
	if err := v.restoreWork(t, mode); err != nil {
		return err
	}
	return v.finishRestore(t, n, cmd, mode)
}

// restoreWork 原岗历史与实际在职均只补上次结束之后的期间。
func (v *exitReview) restoreWork(t *approvalTicket, mode string) error {
	x := v.restore
	history := ""
	if mode == "HISTORY" {
		history = t.revisionRef()
	}
	if !x.Primary.SeatExempt {
		x.Seats.Document = t.seatDocument()
		if err := x.Seats.Apply(v.ctx, v.Tx, v.Now, history); err != nil {
			return err
		}
	}
	return v.restoreEmployment(mode)
}

// restoreEmployment 补回主岗与号额，保留全部原收权、支援和兼岗事实。
func (v *exitReview) restoreEmployment(mode string) error {
	x := v.restore
	if err := v.restorePrimary(); err != nil {
		return err
	}
	if err := v.restoreNumber(); err != nil {
		return err
	}
	// 只补历史时保留离职标记。
	row := v.Tx.HcmPerEmployment.UpdateOne(v.job).Where(j.Version(v.job.Version), j.ValidUntil(v.recovery.From), j.ExitRefNotNil()).
		SetUpdatedAt(v.Now).AddVersion(1)
	if mode != "HISTORY" {
		row.ClearExitRef()
	}
	if x.Until == nil {
		row.ClearValidUntil()
	} else {
		row.SetValidUntil(*x.Until)
	}
	return row.Exec(v.ctx)
}

// restorePrimary 只续接恰在本次截止结束的主岗、岗位依据及待遇轴。
func (v *exitReview) restorePrimary() error {
	p, end, old := v.restore.Primary, v.restore.Until, v.recovery.From
	row := v.Tx.HcmPerSegment.UpdateOne(p).Where(s.Version(p.Version), s.ReplacedByIsNil(), s.ValidUntil(old)).SetUpdatedAt(v.Now).AddVersion(1)
	basis := v.Tx.HcmPerBasis.Update().Where(b.TenantID(p.TenantID), b.SegmentID(p.ID), b.ReplacedByIsNil(), b.ValidUntil(old))
	terms := v.Tx.HcmPerTerm.Update().Where(m.TenantID(p.TenantID), m.EmploymentID(v.job.ID), m.ReplacedByIsNil(), m.ValidUntil(old))
	if end == nil {
		row.ClearValidUntil()
		basis.ClearValidUntil()
		terms.ClearValidUntil()
	} else {
		row.SetValidUntil(*end)
		basis.SetValidUntil(*end)
		terms.SetValidUntil(*end)
	}
	return v.applyPrimary(row, basis, terms)
}

// applyPrimary 原岗没有对应任职依据或状态时不可虚构。
func (v *exitReview) applyPrimary(row *ent.HcmPerSegmentUpdateOne, basis *ent.HcmPerBasisUpdate, terms *ent.HcmPerTermUpdate) error {
	if err := row.Exec(v.ctx); err != nil {
		return err
	}
	count, err := basis.Save(v.ctx)
	if err != nil {
		return err
	}
	if count == 0 {
		return ErrConflict
	}
	// 至少须有结束时的有效状态。
	count, err = terms.Save(v.ctx)
	if err == nil && count == 0 {
		return ErrConflict
	}
	return err
}

// restoreNumber 仅补本工作主号，不触碰永久号及其他公司主号。
func (v *exitReview) restoreNumber() error {
	job, old := v.job, v.recovery.From
	use, err := v.Tx.HcmPerStaffUse.Query().Where(u.TenantID(job.TenantID), u.EmploymentID(job.ID), u.Role("WORK"), u.ValidUntil(old), u.ReplacedByIsNil()).ForUpdate().Only(v.ctx)
	if err != nil {
		return termLookupError(err)
	}
	if use.IdentifierID == nil || use.PersonID != job.PersonID || use.CompanyKey != job.EmployerKey {
		return ErrConflict
	}
	return v.resumeStaff(use)
}

// resumeStaff 工号和原工作归属共同恢复。
func (v *exitReview) resumeStaff(use *ent.HcmPerStaffUse) error {
	job, old, end := v.job, v.recovery.From, v.restore.Until
	staff := v.Tx.HcmPerIdentifier.UpdateOneID(*use.IdentifierID).Where(i.TenantID(job.TenantID), i.PersonID(job.PersonID), i.Namespace(job.EmployerKey), i.Kind("STAFF"),
		i.ValidUntil(old), i.ReplacedByIsNil()).SetUpdatedAt(v.Now).AddVersion(1)
	owner := v.Tx.HcmPerStaffUse.UpdateOne(use).Where(u.Version(use.Version)).SetUpdatedAt(v.Now).AddVersion(1)
	// 只有原期限开放时才重新开放。
	if end == nil {
		staff.ClearValidUntil()
		owner.ClearValidUntil()
	} else {
		staff.SetValidUntil(*end)
		owner.SetValidUntil(*end)
	}
	if err := staff.Exec(v.ctx); err != nil {
		return err
	}
	return owner.Exec(v.ctx)
}

// finishRestore 恢复执行和批准引用一一对应，保留核查时双方与现卡版本。
func (v *exitReview) finishRestore(t, n *approvalTicket, cmd *ent.HcmCommand, mode string) error {
	q := v.restore.check
	basis := map[string]any{"prior": v.cut, "link": v.link, "approval": t.row.ID, "scope": v.restore.Scope, "includesRecovery": v.restore.Active,
		"facts": v.recovery, "applicant": q.Applicant, "checker": q.Checker, "principal": q.Principal, "result": mode, "appliedDays": v.restore.AppliedDays}
	if n != nil {
		basis["newRevision"] = n.row.ID
	}
	if err := t.restoreEvidence(cmd, basis); err != nil {
		return err
	}
	return v.restoreCut(t, n, cmd, mode)
}

// restoreCut 仅历史更新当前清除起点，恢复则封存原指针。
func (v *exitReview) restoreCut(t, n *approvalTicket, cmd *ent.HcmCommand, mode string) error {
	old := v.cut
	row := v.Tx.HcmPerExitCurrent.UpdateOne(old).Where(c.Version(old.Version), c.State("CONFIRMED"), c.ClosedAtIsNil()).SetUpdatedAt(v.Now).AddVersion(1)
	if mode == "HISTORY" {
		return row.SetLastDay(v.restore.Until.AddDate(0, 0, -1)).SetApprovalID(t.row.ID).AddCutoffEpoch(1).Exec(v.ctx)
	}
	if err := row.SetClosedAt(v.Now).Exec(v.ctx); err != nil {
		return err
	}
	if n == nil {
		return nil
	}
	return n.activatePending(t, cmd)
}

// restoreEvidence 以更正指令单独留痕，不覆盖原确认依据。
func (t *approvalTicket) restoreEvidence(cmd *ent.HcmCommand, basis any) error {
	r := t.exitReview.restore.record
	if r == nil || r.Row.ID != t.execution.ID {
		return ErrConflict
	}
	ev := perstore.ExecutionEvidence{Kind: "EXIT_RESTORE", Edition: 1, Digest: orgDigest(basis), Basis: basis}
	_, err := r.Evidence(t.ctx, t.Tx, cmd, ev)
	return err
}
