// 取消意图、尝试封止和终止分别处理，终止后方可另开修订。
package directory

import (
	"fmt"
	api "go-wind-admin/api/gen/go/hcm/service/v1"
	"go-wind-admin/app/admin/service/internal/data/ent"
	x "go-wind-admin/app/admin/service/internal/data/ent/hcmperexclusion"
	h "go-wind-admin/app/admin/service/internal/data/ent/hcmpernumberhold"
	"go-wind-admin/app/admin/service/internal/flow"
	"go-wind-admin/app/admin/service/internal/perstore"
)

// cancelEntry 未到期时不伪造已派发或受阻，保留完整占用。
func (t *entryExecution) cancelEntry() (flow.Execution, error) {
	e := t.current
	if e.State != "READY" || e.AttemptNo != 0 || e.IssueCode != "" {
		return e, ErrConflict
	}
	if !t.facts.Service || t.facts.Arrived || !t.facts.Permanent || t.facts.Evidence == "" {
		return e, ErrForbidden
	}
	e.IssueCode, e.EvidenceRef = "PER_CANCEL", orgDigest(e.Identity, t.facts.Evidence)
	e.Version++
	return e, nil
}

// queryMode 封止指令只能查实权威成功或整单封止。
func (t *entryExecution) queryMode() string {
	if t.current.TerminateCommandID > 0 {
		return "SEAL"
	}
	return "CHECK"
}

// entryEffects 来源和预占只在受控终态下改变。约束在事务提交时再次检查。
func (t *entryExecution) entryEffects(cmd *ent.HcmCommand, next flow.Execution) error {
	if t.registered != nil && (next.State == "APPLIED" || next.State == "TERMINATED") {
		if err := t.completeDocket(cmd, next); err != nil {
			return err
		}
	}
	if next.State != "TERMINATED" {
		return t.adoptSource(next)
	}
	// 仅有真实终止命令和凭据时才释放原来的受理及占用。
	if next.EvidenceRef == "" || next.TerminateCommandID <= 0 {
		return ErrConflict
	}
	if err := t.closeClaim("RELEASED"); err != nil {
		return err
	}
	// 登记单按原修订释放，旧单沿用原预占键。
	if t.registered != nil {
		release := perstore.DocketRelease{Revision: t.row, At: t.Now, Proof: orgDigest(cmd.ID, next.Identity, next.EvidenceRef)}
		return release.Release(t.ctx, t.Tx)
	}
	return t.releaseHeld(orgDigest(cmd.ID, next.Identity, next.TerminateCommandID, next.EvidenceRef))
}

// reopen 终止后的新修订再次进入草稿，不能继承原批准。
func (t *entryExecution) reopen(q *api.PersonnelApprovalAction, req flow.Request, write bool) (*api.PersonnelApprovalReceipt, error) {
	next, err := t.nextDraft()
	if err != nil {
		return nil, err
	}
	// 版本和接手人必须在确认时分别匹配。
	proof := orgDigest(t.Guard, t.current, next, q.Action)
	if !write {
		out := t.receipt()
		out.Proof = proof
		return out, nil
	}
	if q.Proof != proof {
		return nil, ErrConflict
	}
	// 保留原单和旧修订。
	t.Value = next
	if err = t.reviseEntry(); err != nil {
		return nil, err
	}
	return t.logReopen(req)
}

// nextDraft 只依据数据库已保存的封止结果新开草稿。
func (t *entryExecution) nextDraft() (flow.Revision, error) {
	v := t.Value
	d := flow.Decision{Action: "REVISE", Actor: workActor(t.me), Authorized: true, Number: v.Number, Generation: v.Generation, ExpectedVersion: v.Version,
		Terminated: t.current.State == "TERMINATED" && t.current.EvidenceRef != "" && t.current.TerminateCommandID > 0}
	return flow.Decide(v, d)
}

// logReopen 原号继续保留在被终止的修订历史中。
func (t *entryExecution) logReopen(req flow.Request) (*api.PersonnelApprovalReceipt, error) {
	cmd, err := t.workSession.record(req, fmt.Sprint(t.row.ID), "COMPLETED")
	if err != nil {
		return nil, err
	}
	_, err = t.log(cmd, caseRef(t.record.ID), workLog{Revision: t.Value.Number, After: t.Value.Version, Receipt: "DRAFT"})
	return t.receipt(), err
}

// completeDocket 只归还原单本修订的在办和未转实发号，其他单及原工作一律不动。
func (t *entryExecution) completeDocket(cmd *ent.HcmCommand, next flow.Execution) error {
	r, d := t.row, t.registered.Docket
	err := t.Tx.HcmPerExclusion.Update().Where(x.TenantID(r.TenantID), x.CaseID(r.CaseID), x.RevisionID(r.ID),
		x.SubjectKey(d.SubjectKey), x.ClosedAtIsNil()).SetClosedAt(t.Now).SetUpdatedAt(t.Now).AddVersion(1).Exec(t.ctx)
	if err != nil {
		return err
	}
	if next.State == "TERMINATED" {
		err = t.Tx.HcmPerNumberHold.Update().Where(h.TenantID(r.TenantID), h.CaseID(r.CaseID), h.RevisionID(r.ID), h.OwnerIDIsNil(), h.EndedAtIsNil()).
			SetState("RELEASED").SetEndedAt(t.Now).SetUpdatedAt(t.Now).AddVersion(1).Exec(t.ctx)
		if err != nil {
			return err
		}
	}
	// 确认未入职后只能按原内容另开，异常终止仍沿用原处置状态。
	if next.State == "TERMINATED" && cmd.ActionCode == "PER_NO_SHOW" {
		return t.cancelAbsent(cmd)
	}
	return t.moveDocket(d, next.State)
}
