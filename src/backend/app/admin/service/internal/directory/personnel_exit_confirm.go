// 已收权的离职只确认同一工作。确认人不继承提交人资格。
package directory

import (
	"fmt"
	"go-wind-admin/app/admin/service/internal/policy"
	"time"

	api "go-wind-admin/api/gen/go/hcm/service/v1"
	"go-wind-admin/app/admin/service/internal/data/ent"
	c "go-wind-admin/app/admin/service/internal/data/ent/hcmperexitcurrent"
	"go-wind-admin/app/admin/service/internal/flow"
	"go-wind-admin/app/admin/service/internal/orgfacts"
	"go-wind-admin/app/admin/service/internal/perstore"
)

// exitConfirmation 保存一轮持锁核实的原工作和待关闭范围。
type exitConfirmation struct {
	*exitReview                            // 原批准与授权。
	work        perstore.ExitWork          // 真实任职、编制和依据。
	ends        map[string]orgfacts.Period // 应缩短的任职。
	release     map[string]orgfacts.Period // 应释放的实占。
	close       *transferChange            // 复用工号、待遇及交接写入。
}

// confirmExit 在预览及确认两次加锁后分别查停权和当前经办。
func (v *exitReview) confirmExit(q *api.PersonnelApprovalAction, req flow.Request, write bool) (*api.PersonnelApprovalReceipt, error) {
	if v.cut.State != "PENDING" || v.current.State != "READY" || v.job.ExitRef != nil {
		return nil, ErrConflict
	}
	if err := v.checkCutReceipt(); err != nil {
		return nil, err
	}
	if _, err := v.dates.Check(v.arrangement().LastDay); err != nil {
		return nil, ErrConflict
	}
	x := &exitConfirmation{exitReview: v}
	if err := x.inspect(); err != nil {
		return nil, err
	}
	return x.accept(q, req, write)
}

// accept 同一次签名包含实际投递结果、原绑定和每项实占版本。
func (x *exitConfirmation) accept(q *api.PersonnelApprovalAction, req flow.Request, write bool) (*api.PersonnelApprovalReceipt, error) {
	v := x.exitReview
	var err error
	v.uses, err = v.exitUses()
	if err != nil {
		return nil, err
	}
	// 同一预览期间取得新回执也必须重新核验。
	v.proof = orgDigest(v.Guard, v.current, v.cut, v.cutReceipt, v.dates, v.Value.Submitter, workActor(v.me), x.work, x.close.exit, v.uses)
	if !write {
		return v.exitReceipt(v.previewReceipt()), nil
	}
	if q.Proof != v.proof {
		return nil, ErrConflict
	}
	if err := x.commit(req); err != nil {
		return nil, err
	}
	return v.exitReceipt(v.receipt()), nil
}

// exitReceipt 改过期的原确认显示当前实际末日，旧批准内容仍完整保留。
func (v *exitReview) exitReceipt(out *api.PersonnelApprovalReceipt) *api.PersonnelApprovalReceipt {
	v.projectUses(out)
	out.AssignmentLast = v.cut.LastDay.Format(time.DateOnly)
	out.EffectiveOn = v.cut.LastDay.AddDate(0, 0, 1).Format(time.DateOnly)
	return out
}

// origin 从实际绑定还原当前批准修订，不从另一份离职取提交人。
func (v *exitReview) origin() perstore.ExitOrigin {
	return perstore.ExitOrigin{Arrangement: v.arrangement(), Submitter: v.Value.Submitter, Execution: v.current, At: v.Now, Aliases: v.aliases}
}

// inspect 离职只要求当前批准提交人仍具资格，改期审批人不承担确认。
func (x *exitConfirmation) inspect() error {
	a, ok := x.currentHandler()
	m := x.team.Members[a.MemberID]
	if !ok || a != x.Value.Submitter || m == nil || workActor(m) != a || !x.permit(m, "entry", "submit", "DRAFT") {
		return ErrConflict
	}
	if err := x.work.Load(x.ctx, x.Tx, x.job); err != nil {
		return err
	}
	c := perstore.ExitConfirmation{ExitOrigin: x.origin(), Signer: workActor(x.me), Receipt: x.cutReceipt, Work: x.work}
	// 包含已自然结束的段以比对真实历史，不凭最后开放段覆盖其他工作。
	for _, s := range x.work.Segments {
		c.Assignments = append(c.Assignments, formalAssignment(s, x.job, x.owners.docket.SubjectKey))
	}
	var err error
	x.ends, x.release, err = x.locked.Confirm(c)
	if err != nil {
		return err
	}
	q := perstore.Lookup{Tenant: x.job.TenantID, Book: x.row.BookID, Day: x.cut.LastDay.AddDate(0, 0, 1)}
	x.close = &transferChange{termChange: &termChange{approvalTicket: x.approvalTicket, q: q, proof: *x.body.Term, job: x.job}}
	return x.close.exitFacts()
}

// commit 业务事件、最终期间、交接和本地执行结果整笔提交。
func (x *exitConfirmation) commit(req flow.Request) error {
	cmd, err := x.workSession.record(req, fmt.Sprint(x.row.ID), "COMPLETED")
	if err != nil {
		return err
	}
	id, err := x.log(cmd, caseRef(x.record.ID), workLog{Revision: x.Value.Number, Before: x.current.Version, After: x.current.Version + 2, Receipt: x.cut.ID})
	if err != nil {
		return err
	}
	log := &changeBatch{ticket: x.approvalTicket, cmd: cmd.ID, event: id}
	if err = x.endWork(log); err != nil {
		return err
	}
	// 保留原自然止日，不能用截短后的期间当成将来恢复的上限。
	if err = x.recordConfirmation(cmd); err != nil {
		return err
	}
	status, err := x.arrangement().At(x.Now)
	if err != nil {
		return err
	}
	return x.localExitResult(cmd, status.Cutoff)
}

// recordConfirmation 先留完整来源和实际时刻，再用版本推进截止状态。
func (x *exitConfirmation) recordConfirmation(cmd *ent.HcmCommand) error {
	old := x.cut
	basis := map[string]any{"items": x.uses, "until": x.dates.Until, "prior": old, "receipt": x.cutReceipt, "work": orgDigest(x.work), "seats": x.work.Seats, "confirmedAt": x.Now}
	ev := perstore.ExecutionEvidence{Kind: "EXIT_CONFIRM", Edition: 1, Digest: orgDigest(basis), Basis: basis}
	if _, err := x.registered.Evidence(x.ctx, x.Tx, cmd, ev); err != nil {
		return err
	}
	return x.Tx.HcmPerExitCurrent.UpdateOne(old).Where(c.Version(old.Version), c.CutoffEpoch(old.CutoffEpoch), c.State("PENDING"), c.ClosedAtIsNil()).
		SetState("CONFIRMED").SetUpdatedAt(x.Now).AddVersion(1).Exec(x.ctx)
}

// exitReason 确认只复用已冻结的离职说明，关联送审必须另有本次说明。
func exitReason(q *api.PersonnelApprovalAction) bool {
	if q.Action == "CONFIRM_EXIT" {
		return q.Reason == ""
	}
	return orgText(q.Reason)
}

// exitPermit 确认人用执行节点的独立权限，回避员工本人。
func (v *exitReview) exitPermit(action string) bool {
	if action != "CONFIRM_EXIT" {
		return v.authorizedExit(workActor(v.me), action)
	}
	q, ok := v.confirmExitGrant()
	if ok {
		v.projectExitReason(q)
	}
	return ok
}

// confirmExitGrant 确认动作和列表复用同一份授权，原因字段独立核对。
func (v *entryExecution) confirmExitGrant() (policy.Request, bool) {
	// 接手重送后，旧经办即使仍持专项确认权也不得再办理本单。
	if v.formerHandler(workActor(v.me)) {
		return policy.Request{}, false
	}
	q := v.approvalRequest(v.me, "execute", "execute", "READY")
	q.Action = "confirm_exit"
	q.Actor, q.Maker = v.partyRoot(v.me.Person), v.partyRoot(v.owners.docket.SubjectKey)
	if q.Actor == q.Maker || !v.storePermit(v.me, q, v.body.Store) || !v.exitSidePermit(v.me, q) {
		return policy.Request{}, false
	}
	return q, true
}

// replayConfirmation 从原批准执行和确认代回查，不依赖已换代的新安排。
func (v *exitReview) replayConfirmation(ref string) (*api.PersonnelApprovalReceipt, error) {
	if ref != fmt.Sprint(v.row.ID) || v.current.State != "APPLIED" {
		return nil, ErrConflict
	}
	b, err := v.confirmationFacts()
	if err != nil {
		return nil, err
	}
	v.uses = b.Items
	v.cut = b.Prior
	v.useExitDate(v.cut)
	if !v.exitPermit("CONFIRM_EXIT") {
		return nil, ErrForbidden
	}
	return v.exitReceipt(v.receipt()), nil
}
