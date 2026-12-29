// 改期后的原执行只接受本单已落实且仍未封止的一代。
package directory

import (
	"fmt"
	e "go-wind-admin/app/admin/service/internal/data/ent/hcmexecution"
	d "go-wind-admin/app/admin/service/internal/data/ent/hcmperdocket"
	r "go-wind-admin/app/admin/service/internal/data/ent/hcmrevision"
)

// matchAmended 改期执行回执、同根子单、原修订及冻结摘要须一一对应。
func (t *entryExecution) matchAmended(id int64) error {
	v, doc := t.registered.Instruction, t.registered.Docket
	if v.Generation < 2 || doc.Kind != "ENTRY" || t.body.Issued == nil {
		return ErrConflict
	}
	result := fmt.Sprintf("instruction:%d:%d", v.ID, v.Generation)
	amend, err := t.Tx.HcmExecution.Query().Where(e.TenantID(doc.TenantID), e.BookID(doc.BookID), e.ID(id), e.State("APPLIED"),
		e.InputDigest(v.BasisDigest), e.ResultRef(result), e.ReceiptKeyNotNil()).Only(t.ctx)
	if err != nil {
		return ErrConflict
	}
	return t.matchAmendedRevision(amend.RevisionID)
}

// matchAmendedRevision 子单当前批准日必须与未封代完全吻合，不能借用其他改期执行。
func (t *entryExecution) matchAmendedRevision(id int64) error {
	v, doc := t.registered.Instruction, t.registered.Docket
	rev, err := t.Tx.HcmRevision.Query().Where(r.TenantID(doc.TenantID), r.BookID(doc.BookID), r.ID(id), r.ApprovalState("APPROVED"),
		r.BusinessDate(v.EffectiveDay)).Only(t.ctx)
	if err != nil || rev.EffectiveAt == nil {
		return ErrConflict
	}
	ok, err := t.Tx.HcmPerDocket.Query().Where(d.TenantID(doc.TenantID), d.BookID(doc.BookID), d.RootCaseID(doc.CaseID), d.CaseID(rev.CaseID),
		d.ParentRevisionID(doc.RevisionID), d.Kind("ENTRY_DATE"), d.RevisionID(rev.ID), d.Stage("APPLIED")).Exist(t.ctx)
	if err != nil || !ok {
		return ErrConflict
	}
	t.amendedDue = *rev.EffectiveAt
	return t.applyTrial(rev.Payload)
}
