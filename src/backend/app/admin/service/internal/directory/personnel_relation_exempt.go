// 只对明确选定的劳务岗位按新核准原因免占，普通类型必须继续占用。
package directory

import (
	"fmt"
	"slices"

	api "go-wind-admin/api/gen/go/hcm/service/v1"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/app/admin/service/internal/perstore"
)

// relationExemption 申请中只留密封原因引用和原任职段号。
type relationExemption struct {
	Ref      int64    // 本次的受控原因
	Segments []string // 单段工作未指定时按唯一段处理
}

// validRelation 非劳务或明示全部占编不能带入免占资料。
func validRelation(in *api.PersonnelRelationRequest) bool {
	if in == nil || !validRelationPay(in) || in.Occupy == nil || !per.IsKnownRelation(in.Relation) || !validIntent(in, in.EffectiveOn, "") {
		return false
	}
	if in.GetOccupy() {
		return in.ExemptReason == "" && len(in.ExemptSegments) == 0
	}
	if in.Relation != "LABOR" || !orgText(in.ExemptReason) {
		return false
	}
	seen := map[string]bool{}
	// 选择的原段必须唯一，实际归属待工作锁内核对。
	for _, no := range in.ExemptSegments {
		if !per.TermReference(no) || seen[no] {
			return false
		}
		seen[no] = true
	}
	return true
}

// sealRelation 使用本人的受控原因，禁止外传明文或引用其他工作。
func (t *approvalTicket) sealRelation(job *ent.HcmPerEmployment, q *api.PersonnelRelationRequest) error {
	if q.Amount != nil {
		if err := t.sealMoveSalary(job, q.GetAmount()); err != nil {
			return err
		}
	}
	if q.GetOccupy() {
		return nil
	}
	id, err := perstore.SealExemptReason(t.ctx, t.Tx, job, q.ExemptReason)
	if err != nil {
		return err
	}
	t.body.RelationExempt = &relationExemption{Ref: id, Segments: q.ExemptSegments}
	return nil
}

// selectExemptions 按锁内完整范围匹配，跨过后续类型的原件不得整段退占。
func (w *relationWork) selectExemptions(facts []*transferPart) error {
	e := w.body.RelationExempt
	if e == nil {
		return nil
	}
	if e.Ref <= 0 || w.proof.Value != "LABOR" || len(e.Segments) == 0 && len(facts) != 1 {
		return ErrConflict
	}
	return w.matchExemptions(facts, e)
}

// matchExemptions 只在本次可切分的原段上建立原因索引。
func (w *relationWork) matchExemptions(facts []*transferPart, e *relationExemption) error {
	w.exemptions = map[string]string{}
	// 收到的每个段号都必须属于这份工作和本次变更期间。
	for _, p := range facts {
		r := p.Post
		if len(e.Segments) > 0 && !slices.Contains(e.Segments, r.SegmentNo) {
			continue
		}
		if !r.ValidFrom.Before(w.q.Day) && !w.wholeHistory(p) || w.previous.ValidUntil != nil && (r.ValidUntil == nil || r.ValidUntil.After(*w.previous.ValidUntil)) {
			return ErrConflict
		}
		w.exemptions[r.SegmentNo] = fmt.Sprint(e.Ref)
	}
	if len(w.exemptions) != max(1, len(e.Segments)) {
		return ErrConflict
	}
	return nil
}

// exemptRef 接续段只接收本次获批的原因，没有选择则继续占用。
func (w *relationWork) exemptRef(r *ent.HcmPerSegment) *int64 {
	if w.exemptions[r.SegmentNo] == "" {
		return nil
	}
	return &w.body.RelationExempt.Ref
}
