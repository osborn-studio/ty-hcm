// 用工类型生效日切出占免变化的后半段，岗位、部门和份额不变，换组只接续主岗的责任。
package directory

import (
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/perstore"
)

// continuePosts 同批接续主岗和兼岗，先分配真实段号再批量保存依据。
func (w *relationWork) continuePosts(log *changeBatch, parts []*transferPart) error {
	var batch []*ent.HcmPerSegmentCreate
	for _, p := range parts {
		batch = append(batch, w.nextPost(p.Post))
	}
	rows, err := w.Tx.HcmPerSegment.CreateBulk(batch...).Save(w.ctx)
	if err != nil {
		return err
	}
	var facts []*ent.HcmPerBasisCreate
	for i, r := range rows {
		log.add("SEGMENT", r.ID, 1)
		// 每份依据均以本次核准的类型、原岗位和实际接续日重新封存。
		for _, b := range parts[i].Basis {
			row, e := w.nextBasis(b, r)
			if e != nil {
				return e
			}
			facts = append(facts, row)
		}
	}
	return w.saveBases(log, facts)
}

// nextPost 不改派出任职的责任、工作地和工号，实占使用提交前确定的段号。
func (w *relationWork) nextPost(r *ent.HcmPerSegment) *ent.HcmPerSegmentCreate {
	row := w.Tx.HcmPerSegment.Create().SetTenantID(w.q.Tenant).SetOriginBookID(w.q.Book).SetRevisionID(w.row.ID).SetEmploymentID(w.job.ID).
		SetSeatExempt(w.exemptRef(r) != nil).SetNillableExemptRef(w.exemptRef(r)).SetSegmentNo(w.continuation(r)).SetValidFrom(w.q.Day).SetNillableValidUntil(r.ValidUntil).SetKind(r.Kind).SetOrgID(r.OrgID).
		SetNillableDepartmentID(r.DepartmentID).SetNillableSupervisorID(r.SupervisorID).SetWorksiteKey(r.WorksiteKey).SetSiteZone(r.SiteZone).
		SetPositionKey(r.PositionKey).SetShareKey(r.ShareKey).SetFte(r.Fte).SetQuotaKey(r.QuotaKey).SetOccupancyKey(r.OccupancyKey).
		SetPayGroup(r.PayGroup).SetPayorKey(r.PayorKey).SetCurrency(r.Currency).SetProofRef(w.revisionRef())
	if w.group != nil && w.segment.ID == r.ID {
		d := w.group.proof.Target
		row.SetPayGroup(d.PayGroup).SetPayorKey(d.Payor).SetCurrency(d.Currency)
	}
	return row
}

// continuation 本单的服务端受理键与原段号确定唯一后继。
func (w *relationWork) continuation(r *ent.HcmPerSegment) string {
	return "R" + orgDigest(w.q.Key, r.SegmentNo)[:30]
}

// nextBasis 在已批准的责任正文中固定本次工作的类型和接续任职。
func (w *relationWork) nextBasis(b *ent.HcmPerBasis, r *ent.HcmPerSegment) (*ent.HcmPerBasisCreate, error) {
	p := w.proof
	key := b.ObjectKey
	if w.group != nil && r.Kind == "PRIMARY" {
		p.Target = w.group.proof.Target
		if b.Kind == "PAY_GROUP" {
			key = r.PayGroup
		}
	}
	// 续段沿用原依据来源，事实和摘要按新生效段重建。
	raw, digest, err := perstore.RelationBasis(b, r, p)
	if err != nil {
		return nil, err
	}
	return w.Tx.HcmPerBasis.Create().SetTenantID(w.q.Tenant).SetOriginBookID(w.q.Book).SetRevisionID(w.row.ID).SetSegmentID(r.ID).
		SetValidFrom(r.ValidFrom).SetNillableValidUntil(r.ValidUntil).SetKind(b.Kind).SetSourceKey(b.SourceKey).SetObjectKey(key).
		SetSourceVersion(b.SourceVersion).SetEvidence(r.ProofRef).SetFacts(raw).SetDigest(digest), nil
}

// saveBases 新责任版本和变更清单随原单一起提交。
func (w *relationWork) saveBases(log *changeBatch, facts []*ent.HcmPerBasisCreate) error {
	rows, err := w.Tx.HcmPerBasis.CreateBulk(facts...).Save(w.ctx)
	if err != nil {
		return err
	}
	for _, r := range rows {
		log.add("BASIS", r.ID, 1)
	}
	return nil
}
