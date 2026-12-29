// 启用来源与旧入职、异动各走自己的严格格式，正文类型由实际行唯一决定。
package perstore

import (
	"encoding/json"
	"time"

	"go-wind-admin/app/admin/service/internal/data/ent"
)

// readOpeningFacts 按固定标签核对全部字段。重编码使漏键、零值替代和别名都无法通过摘要。
func readOpeningFacts(r *ent.HcmPerBasis) (openingFacts, error) {
	var f openingFacts
	if r.ProofSchema != "OPENING" || decode(r.Facts, &f) != nil || f.Schema != r.ProofSchema || f.Version != 1 {
		return f, errPayrollInvalid
	}
	raw, err := json.Marshal(f)
	if err != nil {
		return f, errPayrollInvalid
	}
	body, err := normalizedSpec(raw)
	original, bad := normalizedSpec(r.Facts)
	if bad != nil || digest(original) != r.Digest || err != nil || digest(body) != r.Digest || !f.matchesRow(r) || !f.references() {
		return f, errPayrollInvalid
	}
	return f, nil
}

// matchesRow 验证受理范围、业务对象和同一有效起日，关闭后的行可以缩短上界。
func (f openingFacts) matchesRow(r *ent.HcmPerBasis) bool {
	return f.Tenant == r.TenantID && f.Book == r.OriginBookID && f.Segment == r.SegmentID && f.Revision == r.RevisionID &&
		f.Kind == r.Kind && f.Object == r.ObjectKey && f.Key == r.SourceKey && f.Edition == r.SourceVersion &&
		f.Proof == r.Evidence && f.From == r.ValidFrom.Format(time.DateOnly) && f.Until == ""
}

// references 核准对象和权限凭据必须完整，原单和政策不可相互替代。
func (f openingFacts) references() bool {
	return f.Group > 0 && len(f.GroupDigest) == 64 && f.Line > 0 && f.Review > 0 && f.Check > 0 &&
		f.Enable > 0 && f.EnabledVersion > 0 && f.Post > 0 && f.OrgVersion > 0 &&
		f.Policy > 0 && len(f.PolicyDigest) == 64 && f.Approval != ""
}

// checkOpening 未打卡的启用员工按原组核准文件验工作，不进入入职凭证解码器。
func (c *payrollCheck) checkOpening(r *ent.HcmPerBasis) error {
	f, err := readOpeningFacts(r)
	if err != nil || !c.sameOpening(f) {
		return errPayrollInvalid
	}
	if c.opening == nil {
		c.opening = &f
	}
	if c.opening.openingOrigin != f.openingOrigin || c.opening.openingDuties != f.openingDuties {
		return errPayrollInvalid
	}
	// 同类别原件必须完全一致，职责各方和成本分别另验。
	c.proofs[r] = f.assignment()
	return c.proofAssignment(c.proofs[r])
}

// sameOpening 仅认原始启用主职且由同一核准决定形成的工作。
func (c *payrollCheck) sameOpening(f openingFacts) bool {
	j, s := c.job, c.seg
	return j.ID == f.Job && j.EmploymentNo == f.Employment && s.RevisionID == f.Revision && j.RevisionID == f.Revision &&
		j.OriginBookID == f.Book && j.RelationProof == f.Proof && s.ProofRef == f.Proof && s.Kind == "PRIMARY" &&
		f.matchesSeat(s) && j.ValidFrom.Equal(s.ValidFrom) && s.ValidFrom.Format(time.DateOnly) == f.From
}

// matchesSeat 占编保留原版核对，免占必须为同一劳务段和凭据。
func (f openingFacts) matchesSeat(s *ent.HcmPerSegment) bool {
	if !f.SeatExempt {
		return f.Exempt == 0 && !s.SeatExempt && s.ExemptRef == nil
	}
	return f.Exempt > 0 && f.Relation == "LABOR" && s.SeatExempt && s.ExemptRef != nil && *s.ExemptRef == f.Exempt
}
