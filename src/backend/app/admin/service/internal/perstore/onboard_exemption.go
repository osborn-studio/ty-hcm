// 免占说明与原批准件合成同一版本的依据，工资回查和调动都只认这一份正文。
package perstore

import (
	"encoding/json"

	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/roles"
)

// entryBasis 扩展已生效的依据，禁止外部事先塞入批准原件。
type entryBasis struct {
	EntryProof        // 到岗已核原件
	SeatExempt bool   `json:"seatExempt,omitempty"` // 是否免占
	ExemptRef  *int64 `json:"exemptRef,omitempty"`  // 当前人名下的密封说明
}

// ExemptBasis 只对传入的本次依据副本补充受控引用，不改原始审批政策。
func (r OnboardRows) ExemptBasis(p *ent.HcmPerPolicy) error {
	if r.ExemptRef == nil {
		return nil
	}
	var v entryBasis
	if decode(p.Spec, &v.EntryProof) != nil || v.Relation != "LABOR" || v.Segment != r.Segment || *r.ExemptRef <= 0 {
		return roles.ErrConflict
	}
	v.SeatExempt, v.ExemptRef = true, r.ExemptRef
	raw, err := json.Marshal(v)
	if err != nil {
		return err
	}
	// 与调动和工资回查共用相同的规范化摘要。
	p.Spec, err = normalizedSpec(raw)
	if err != nil {
		return err
	}
	p.Digest = digest(p.Spec)
	return nil
}

// validExemption 普通入职不附带免占说明，免占依据则只接受带有效引用的劳务。
func (v entryBasis) validExemption() bool {
	if !v.SeatExempt {
		return v.ExemptRef == nil
	}
	return v.Relation == "LABOR" && v.ExemptRef != nil && *v.ExemptRef > 0
}

// sameExemption 入职依据必须与任职段本人免占选择完全相同，调入另按目标核验。
func (v payrollProof) sameExemption(seg *ent.HcmPerSegment) bool {
	if v.term != nil {
		return true
	}
	if v.exempt == nil {
		return !seg.SeatExempt && seg.ExemptRef == nil
	}
	return seg.SeatExempt && seg.ExemptRef != nil && *seg.ExemptRef == *v.exempt
}
