// 本人声明始终属于实际声明人和原修订。换稿不代签，不转用旧核验结论。
package directory

import (
	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/data/ent"
	h "go-wind-admin/app/admin/service/internal/data/ent/hcmperevidence"
	r "go-wind-admin/app/admin/service/internal/data/ent/hcmrevision"
	"go-wind-admin/app/admin/service/internal/perstore"
)

// reopenedDeclaration 齐全未变的受控重开允许未确认送审，到岗仍受同一确认门槛限制。
func (t *approvalTicket) reopenedDeclaration(d *ent.HcmPerDocket) error {
	ok, err := perstore.ReopenedEntry(t.ctx, t.Tx, d)
	if err != nil || !ok {
		return ErrConflict
	}
	record, err := perstore.ProxyStatus(t.ctx, t.Tx, d)
	if err == nil && !record.CanSubmit() {
		return ErrConflict
	}
	return err
}

// issuedTruth 本人本次声明直接核对，历史声明还必须核实同一原单和本人资料。
func (t *approvalTicket) issuedTruth(d *ent.HcmPerDocket, f data.FormContent) error {
	proof, err := t.Tx.HcmPerEvidence.Query().Where(h.ID(f.Truth), h.TenantID(d.TenantID), h.BookID(d.BookID),
		h.ActorKey(d.SubjectKey), h.PrincipalKeyIsNil(), h.EventKey("ENTRY_TRUTH")).Only(t.ctx)
	if ent.IsNotFound(err) {
		return ErrConflict
	}
	if err != nil || proof.RevisionID == d.RevisionID {
		return err
	}
	// 仅原单已撤回或退回的历史修订，不能引用另一单的本人声明。
	ok, err := t.Tx.HcmRevision.Query().Where(r.ID(proof.RevisionID), r.TenantID(d.TenantID), r.BookID(d.BookID),
		r.CaseID(d.CaseID), r.FormKey("entry"), r.RevisionNoLT(t.row.RevisionNo), r.ApprovalStateIn("WITHDRAWN", "RETURNED")).Exist(t.ctx)
	if err != nil {
		return err
	}
	if !ok || t.row.PreviousID == nil {
		return ErrConflict
	}
	return t.verifyArchivedTruth(proof, f)
}

// verifyArchivedTruth 以签署稿换版时冻结的完整引用为准，多次退撤也不复制证明。
func (t *approvalTicket) verifyArchivedTruth(proof *ent.HcmPerEvidence, f data.FormContent) error {
	a, err := t.Tx.HcmPerEvidence.Query().Where(h.TenantID(proof.TenantID), h.BookID(proof.BookID),
		h.RevisionID(proof.RevisionID), h.EventKey("ENTRY_REVISE")).Only(t.ctx)
	if ent.IsNotFound(err) || ent.IsNotSingular(err) {
		return ErrConflict
	}
	if err != nil {
		return err
	}
	if a.Digest != orgDigest(a.Basis) || !data.SameEntryDeclaration(a, f) {
		return ErrConflict
	}
	return nil
}
