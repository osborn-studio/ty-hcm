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
	// 改期沿用原入职来源，不另占来源，也不另退原单。
	if t.dateChild() {
		return nil
	}
	return t.sourceClaim().reserve()
}

// personnelSource 实际版本、摘要和原件稳定键共同标识一次业务受理。
type personnelSource struct {
	*workSession
	revision *ent.HcmRevision // 本次修订
	system   string           // 上游系统
	kind     string           // 原件类型
	key      string           // 登记或原号来源
	version  string           // 原件版次
	digest   string           // 冻结内容
}

// sourceClaim 普通审批和独立核对使用同一套来源防重。
func (t *approvalTicket) sourceClaim() personnelSource {
	return personnelSource{t.workSession, t.row, t.body.SourceSystem, t.sourceKind(), t.claimKey(), t.body.Version, t.claimDigest()}
}

// reserve 在原单事务内登记唯一在办来源。
func (t personnelSource) reserve() error {
	r := t.revision
	err := t.Tx.HcmPerClaim.Create().SetTenantID(r.TenantID).SetBookID(r.BookID).SetRevisionID(r.ID).
		SetSourceSystem(t.system).SetSourceKind(t.kind).SetSourceKey(t.key).SetSourceVersion(t.version).
		SetDigest(t.digest).SetState("OPEN").Exec(t.ctx)
	if ent.IsConstraintError(err) {
		return ErrConflict
	}
	return err
}

// closeClaim 仅原来源与修订可关闭占用。
func (t *approvalTicket) closeClaim(state string) error { return t.sourceClaim().close(state) }

// close 原账套、实际修订和原件版次都须一致。
func (t personnelSource) close(state string) error {
	r := t.revision
	n, err := t.Tx.HcmPerClaim.Update().Where(claim.TenantID(r.TenantID), claim.BookID(r.BookID), claim.RevisionID(r.ID),
		claim.SourceSystem(t.system), claim.SourceKind(t.kind), claim.SourceKey(t.key), claim.SourceVersion(t.version),
		claim.Digest(t.digest), claim.State("OPEN")).SetState(state).SetClosedAt(t.Now).SetUpdatedAt(t.Now).AddVersion(1).Save(t.ctx)
	if err == nil && n != 1 {
		return ErrConflict
	}
	return err
}
