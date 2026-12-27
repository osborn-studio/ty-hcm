// 离职沿用原任职的免占依据，不能把缺席位当作免占。
package perstore

import (
	"context"

	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/flow"
)

// approvedExempt 副岗保留原先逐段核准规则，主岗只认本段现行的原件。
func (w ExitWork) approvedExempt(p *ent.HcmPerSegment) bool {
	if p.Kind != "PRIMARY" {
		return p.SeatExempt && p.ExemptRef != nil
	}
	var rows []*ent.HcmPerBasis
	for _, b := range w.Basis {
		if b.SegmentID == p.ID && b.RevisionID == p.RevisionID && b.TenantID == p.TenantID && b.OriginBookID == p.OriginBookID && b.ReplacedBy == nil {
			rows = append(rows, b)
		}
	}
	return ExemptBasis(p, rows)
}

// exemptionRefs 仅核在职末段或与原离职同时结束的主岗，早已结束的主岗不随之复查。
func (w ExitWork) exemptionRefs(j *ent.HcmPerEmployment) ([]int64, error) {
	var refs []int64
	for _, p := range w.Segments {
		if !p.SeatExempt || p.Kind != "PRIMARY" || p.ValidUntil != nil && (j.ValidUntil == nil || !p.ValidUntil.Equal(*j.ValidUntil)) {
			continue
		}
		if j.RelationKind != "LABOR" || p.TenantID != j.TenantID || p.EmploymentID != j.ID || !w.approvedExempt(p) {
			return nil, flow.ErrConflict
		}
		// 已有实占或历史释放记录的段不允许再被表述为原始免占。
		for _, s := range w.Seats {
			if s.SegmentID != nil && *s.SegmentID == p.ID {
				return nil, flow.ErrConflict
			}
		}
		refs = append(refs, *p.ExemptRef)
	}
	return refs, nil
}

// loadExemption 只批量核验同一人的免占原因，普通离职不依赖保管库。
func (w *ExitWork) loadExemption(ctx context.Context, tx *ent.Tx, j *ent.HcmPerEmployment) error {
	w.Exemption = nil
	refs, err := w.exemptionRefs(j)
	if err != nil || len(refs) == 0 {
		return err
	}
	w.Exemption, err = ExemptionReasons(ctx, tx, j, refs)
	return err
}
