// 替代回查只按当次签署返回冻结修订。状态变更另查，不拼接后续审批。
package directory

import (
	"encoding/json"
	api "go-wind-admin/api/gen/go/hcm/service/v1"
	"go-wind-admin/app/admin/service/internal/data/ent"
	h "go-wind-admin/app/admin/service/internal/data/ent/hcmevent"
	e "go-wind-admin/app/admin/service/internal/data/ent/hcmperevidence"
	r "go-wind-admin/app/admin/service/internal/data/ent/hcmrevision"
	"go-wind-admin/app/admin/service/internal/per"
	"time"
)

// repeatVerification 从当次原件恢复执行版本和截止，不能重放已封存后的执行或交接号。
func (t *entryExecution) repeatVerification(c *ent.HcmCommand) (*api.PersonnelApprovalReceipt, error) {
	ev, err := t.Tx.HcmPerEvidence.Query().Where(e.TenantID(c.TenantID), e.BookID(t.row.BookID), e.CommandID(c.ID), e.RevisionID(t.row.ID),
		e.BindingID(t.me.BindingID), e.ActorKey(t.me.Person), e.EventKeyHasPrefix("EXIT_VERIFY-")).Only(t.ctx)
	if err != nil {
		return nil, err
	}
	var v exitVerification
	if json.Unmarshal(ev.Basis, &v) != nil || orgDigest(v) != ev.Digest || v.Revision != t.row.ID || v.Execution != t.execution.ID {
		return nil, ErrConflict
	}
	return t.verifiedReceipt(v)
}

// verifiedReceipt 独立核实不改变原单审批版本。
func (t *entryExecution) verifiedReceipt(v exitVerification) (*api.PersonnelApprovalReceipt, error) {
	last, err := time.Parse(time.DateOnly, v.Last)
	if err != nil {
		return nil, ErrConflict
	}
	t.exitDate = last.AddDate(0, 0, 1).Format(time.DateOnly)
	if !t.replacementPermit(workActor(t.me), "VERIFY_EXIT_REPLACEMENT") {
		return nil, ErrForbidden
	}
	// 按当时的执行状态投影，不附带后续生效结果。
	saved := *t.execution
	saved.State, saved.Version, saved.IssueCode = v.State, v.Version, &v.Issue
	raw := *t.ticket
	raw.execution = &saved
	ticket := *t.approvalTicket
	ticket.ticket = &raw
	out := ticket.receipt()
	out.EffectiveOn, out.AssignmentLast = last.AddDate(0, 0, 1).Format(time.DateOnly), v.Last
	return out, nil
}

// repeatReplacement 命令只指向签署时的修订，退回后的草稿不能被当成本次结果。
func (t *entryExecution) repeatReplacement(c *ent.HcmCommand) (*api.PersonnelApprovalReceipt, error) {
	id, err := per.RecordID(c.ResultRef)
	if err != nil {
		return nil, ErrConflict
	}
	row, err := t.Tx.HcmRevision.Query().Where(r.ID(id), r.TenantID(c.TenantID), r.BookID(t.row.BookID), r.FormKey("exit"), r.SubmitterBindingID(t.me.BindingID)).Only(t.ctx)
	if err != nil {
		return nil, err
	}
	child := &approvalTicket{ticket: &ticket{workSession: t.workSession, row: row}}
	if !child.decode() || child.Value.Owner != workActor(t.me) || child.body.Replacement == nil || child.body.Replacement.Revision != t.row.ID {
		return nil, ErrConflict
	}
	// 新提交时的首个不在册日由本次修订独立冻结。
	t.exitDate = child.body.Data.GetArrivalDate()
	if !t.replacementPermit(workActor(t.me), "EXIT_REPLACE") {
		return nil, ErrForbidden
	}
	child.owners, child.showExitReason = t.owners, t.showExitReason
	return child.sentReplacement(c)
}

// sentReplacement 新建替代只允许一次送审，首步候选池固定为第一代。
func (t *approvalTicket) sentReplacement(c *ent.HcmCommand) (*api.PersonnelApprovalReceipt, error) {
	row := t.row
	ev, err := t.Tx.HcmEvent.Query().Where(h.TenantID(c.TenantID), h.BookID(t.row.BookID), h.CommandID(c.ID), h.EventCode(c.ActionCode), h.ActorKey(c.ActorKey), h.ObjectKey(caseRef(row.CaseID))).Only(t.ctx)
	if err != nil {
		return nil, err
	}
	var l workLog
	if json.Unmarshal(ev.Details, &l) != nil || l.Revision != row.RevisionNo || l.Receipt != "PENDING" || l.After <= 0 {
		return nil, ErrConflict
	}
	t.Value.Version, t.Value.Generation, t.Value.State = l.After, 1, "PENDING"
	return t.receipt(), nil
}
