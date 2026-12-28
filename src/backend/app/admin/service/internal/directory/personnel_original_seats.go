// 原段席位按企业和真实任职整组校验。保留旧批准单片的摘要格式。
package directory

import (
	"time"

	"go-wind-admin/app/admin/service/internal/data/ent"
	b "go-wind-admin/app/admin/service/internal/data/ent/hcmperbasis"
	"go-wind-admin/app/admin/service/internal/perstore"
	"go-wind-admin/app/admin/service/internal/roles"
)

// parentCoverage 免占父段须以本人的核准原因与原岗位的有效名额依据覆盖整次支援。
func (x *transferChange) parentCoverage(rows []*ent.HcmPerSeat, end time.Time) error {
	p := x.segment
	if !p.SeatExempt {
		if p.ExemptRef != nil || !coveredOriginal(p, rows) {
			return roles.ErrConflict
		}
		return nil
	}
	// 免占不产生实占，不能用空席位替代受控依据。
	facts, err := x.Tx.HcmPerBasis.Query().Where(b.TenantID(x.q.Tenant), b.SegmentID(p.ID), b.RevisionID(p.RevisionID),
		b.Kind("QUOTA"), b.ReplacedByIsNil(), b.ValidFromLTE(x.q.Day), b.Or(b.ValidUntilIsNil(), b.ValidUntilGTE(end))).ForShare().All(x.ctx)
	if err != nil {
		return err
	}
	if x.job.RelationKind != "LABOR" || len(rows) != 0 || !perstore.ExemptBasis(p, facts) {
		return roles.ErrConflict
	}
	x.digest = orgDigest(x.digest, facts)
	return x.checkExemptions()
}

// originalEvidence 冻结本次依赖的全部切片，按业务日及主键稳定排序。
func (x *transferChange) originalEvidence() any {
	if len(x.parts) != 0 {
		return []any{x.original, x.parts}
	}
	if len(x.exitProof) != 0 {
		return x.exitProof
	}
	if len(x.original) == 1 {
		return x.original[0]
	}
	return x.original
}

// coveredOriginal 按业务日期验证没有缺口、重叠、错误份额或无效历史。
func coveredOriginal(p *ent.HcmPerSegment, rows []*ent.HcmPerSeat) bool {
	next := &p.ValidFrom
	for _, r := range rows {
		if next == nil || r == nil || !next.Equal(r.ValidFrom) || !matchesOriginal(p, r) {
			return false
		}
		next = r.ValidUntil
	}
	return len(rows) > 0 && (next == nil && p.ValidUntil == nil || next != nil && p.ValidUntil != nil && next.Equal(*p.ValidUntil))
}

// matchesOriginal 旧制份额与新版单位按各自原始证据核对，已释放历史须确有末日。
func matchesOriginal(p *ent.HcmPerSegment, r *ent.HcmPerSeat) bool {
	return r.TenantID == p.TenantID && r.SegmentID != nil && *r.SegmentID == p.ID && r.SegmentNo == p.SegmentNo &&
		r.SupersededBy == nil && (r.State == "USED" || r.State == "RELEASED" && r.ValidUntil != nil) &&
		(r.ValidUntil == nil || r.ValidFrom.Before(*r.ValidUntil)) && r.QuotaKey == p.QuotaKey && r.ShareKey == p.ShareKey && r.OccupancyKey == p.OccupancyKey &&
		(r.Amount == "1" || r.Amount == p.Fte && r.Amount != "")
}
