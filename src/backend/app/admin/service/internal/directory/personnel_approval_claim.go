// 在办来源与草稿分离。冻结受理时登记，终审通过后仍保留到正式执行。
package directory

import (
	"go-wind-admin/app/admin/service/internal/data/ent"
	claim "go-wind-admin/app/admin/service/internal/data/ent/hcmperclaim"
)

// claimDigest 按受控域、原始行、来源内容和业务字段识别同一输入。
func (t *approvalTicket) claimDigest() string {
	p := t.body
	return orgDigest(p.SourceSystem, t.sourceKind(), p.Key, p.Version, p.Digest, p.Store, p.Data)
}

// claimEntry 企业内同一来源仅可在办一次，并由数据库排除已采用的版本。
func (t *approvalTicket) claimEntry() error {
	if err := t.reserveDocket(); err != nil {
		return err
	}
	r, p := t.row, t.body
	err := t.Tx.HcmPerClaim.Create().SetTenantID(r.TenantID).SetBookID(r.BookID).SetRevisionID(r.ID).
		SetSourceSystem(p.SourceSystem).SetSourceKind(t.sourceKind()).SetSourceKey(t.claimKey()).SetSourceVersion(p.Version).
		SetDigest(t.claimDigest()).SetState("OPEN").Exec(t.ctx)
	if ent.IsConstraintError(err) {
		return ErrConflict
	}
	return err
}

// closeClaim 只关闭原账套、当前修订、内容与版本仍一致的在办来源。
func (t *approvalTicket) closeClaim(state string) error {
	r, p := t.row, t.body
	n, err := t.Tx.HcmPerClaim.Update().Where(claim.TenantID(r.TenantID), claim.BookID(r.BookID), claim.RevisionID(r.ID),
		claim.SourceSystem(p.SourceSystem), claim.SourceKind(t.sourceKind()), claim.SourceKey(t.claimKey()), claim.SourceVersion(p.Version),
		claim.Digest(t.claimDigest()), claim.State("OPEN")).SetState(state).SetClosedAt(t.Now).SetUpdatedAt(t.Now).AddVersion(1).Save(t.ctx)
	if err == nil && n != 1 {
		return ErrConflict
	}
	return err
}
