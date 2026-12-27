// 替代只在终审时生效。原执行、截止及排他与新审批同事务办理。
package directory

import (
	"encoding/json"

	"go-wind-admin/app/admin/service/internal/data/ent"
	d "go-wind-admin/app/admin/service/internal/data/ent/hcmperdocket"
	"go-wind-admin/app/admin/service/internal/flow"
	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/app/admin/service/internal/perstore"
)

// recheckReplacement 预览、确认分别重读同根原单、在办、终结证据和个人资格。
func (t *approvalTicket) recheckReplacement() error {
	link := t.body.Replacement
	if link == nil || t.pool == nil || t.pool.chosen == nil || t.Value.Owner != t.Value.Submitter || !t.openClaim() {
		return ErrConflict
	}
	original, err := t.executionTicket(link.Case)
	if err != nil {
		return err
	}
	v, err := original.replacementBasis(t.row.ID)
	if err != nil {
		return err
	}
	// 核实依据与送审时采用的原件逐项核对。
	if err = v.checkApplication(t); err != nil {
		return err
	}
	t.substitution = v
	return nil
}

// checkApplication 同一人、同一工作、同一内容、同一截止，不接收改值或替换的核实凭据。
func (v *replacementCheck) checkApplication(t *approvalTicket) error {
	link, review, err := v.findReview()
	if err != nil {
		return err
	}
	if !v.sameExit(t, link) {
		return ErrConflict
	}
	_, principal := t.winner("APPROVE")
	review.Applicant, review.Signer, review.Principal = t.Value.Submitter, workActor(t.me), valueOf(principal)
	if err = v.eligibleReplacement(review); err != nil {
		return err
	}
	v.principal = review.Principal
	return nil
}

// sameExit 核对不可变原件及实际登记，不仅比较请求中的原单号。
func (v *replacementCheck) sameExit(t *approvalTicket, link *exitLink) bool {
	a, b := v.registered.Docket, t.owners.docket
	var copy exitLink
	if json.Unmarshal(b.Form, &copy) != nil || copy != *link || *t.body.Replacement != copy || b.BasisDigest != orgDigest(link) {
		return false
	}
	p := v.body.entryPayload
	p.Owner, p.Replacement = t.Value.Submitter.PersonKey, link
	return orgDigest(p) == orgDigest(t.body.entryPayload) && b.RootCaseID == a.RootCaseID && valueOf(b.ParentRevisionID) == a.RevisionID &&
		a.SubjectKey == b.SubjectKey && a.OrgID == b.OrgID && valueOf(a.PersonID) == valueOf(b.PersonID) && valueOf(a.EmploymentID) == valueOf(b.EmploymentID)
}

// applyReplacement 新审批已生成待执行指令，原安排仍须唯一且审批期间没有新的改动。
func (t *approvalTicket) applyReplacement(cmd *ent.HcmCommand) error {
	v := t.substitution
	if v == nil || t.execution == nil || t.execution.InitiatorBindingID != t.Value.Submitter.BindingID || v.except != t.row.ID {
		return ErrConflict
	}
	cut, busy, err := perstore.LoadExitInterlock(t.ctx, t.Tx, v.registered.Docket, t.row.ID)
	if err != nil {
		return err
	}
	if cut == nil || cut.ID != v.cut.ID || cut.Version != v.cut.Version || busy != (per.ExitInterlock{}) {
		return ErrConflict
	}
	// 原单失效和新单生效之间无可提交窗口。
	if err = v.sealReplaced(cmd); err != nil {
		return err
	}
	if err = t.promoteReplacement(); err != nil {
		return err
	}
	return t.inheritExitCut(cmd, cut)
}

// sealReplaced 使用执行域独立的 REPLACE 判定。原编制、交接和预留不走通用终止的归还分支。
func (v *replacementCheck) sealReplaced(cmd *ent.HcmCommand) error {
	v.closing.Basis, v.closing.Permanent = orgDigest(v.verified), true
	p := v.closeReview("REPLACE", "离职替代终审批准", cmd.ID)
	p.ReplacementApproved = true
	p.Current.PrincipalKey = v.partyRoot(v.principal)
	p.Signed = p.Current
	next, err := flow.ResolvePersonnelExecution(v.current, p)
	if err != nil {
		return err
	}
	if _, err = v.executionEvidence(cmd, "CLOSE", next.Version, next); err != nil {
		return err
	}
	return v.closeOriginal(next)
}

// closeOriginal 只收回原单的办理键和来源。
func (v *replacementCheck) closeOriginal(next flow.Execution) error {
	if err := v.registered.Seal(v.ctx, v.Tx); err != nil {
		return err
	}
	if err := v.closeClaim("RELEASED"); err != nil {
		return err
	}
	if err := v.completeDocket(next); err != nil {
		return err
	}
	return v.persistExecution(next)
}

// promoteReplacement 关闭替代申请的临时排他，接续同一员工的离职排他。
func (t *approvalTicket) promoteReplacement() error {
	row := t.owners.docket
	held, err := t.openDocketExclusion(row).Only(t.ctx)
	if err != nil {
		return err
	}
	if held.Kind != "EXIT_REPLACE" {
		return ErrConflict
	}
	if err = t.Tx.HcmPerExclusion.UpdateOne(held).SetClosedAt(t.Now).SetUpdatedAt(t.Now).AddVersion(1).Exec(t.ctx); err != nil {
		return err
	}
	// recordDocket 在此事务内按原版本推进批准阶段。
	if err = t.Tx.HcmPerDocket.UpdateOne(row).Where(d.Kind("EXIT_REPLACE"), d.Version(row.Version)).SetKind("EXIT").Exec(t.ctx); err != nil {
		return err
	}
	row.Kind = "EXIT"
	return perstore.ReserveDocket(t.ctx, t.Tx, row)
}

// checkExitInProgress 替代审批中原执行不能恢复或再次办理；未知结果仍允许查证。
func (t *entryExecution) checkExitInProgress(action string) error {
	if t.business() != "EXIT" || action == "CHECK" || t.owners == nil || t.owners.docket.EmploymentID == nil {
		return nil
	}
	_, busy, err := perstore.LoadExitInterlock(t.ctx, t.Tx, t.owners.docket, 0)
	if err == nil && busy != (per.ExitInterlock{}) {
		return ErrConflict
	}
	return err
}
