// 已获准的劳务主岗无需释放席位，但必须仍能核实任职依据。
package perstore

import (
	"testing"

	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/orgfacts"
)

// TestPER0051ExemptEvidence 免占仅凭标志不成立，改段、换引用或补一行实占均须拒绝。
func TestPER0051ExemptEvidence(t *testing.T) {
	w := laborFacts51(t)
	a := orgfacts.Assignment{Segment: "s1", Occupancy: "o1", Kind: "PRIMARY"}
	span := orgfacts.Period{From: "2026-12-25"}
	if used, err := w.occupied(a, span); err != nil || used {
		t.Fatal("有免占原件却要求实占", err)
	}
	for name, change := range invalidEvidence51() {
		// 各项独立还原，避免前一项已拒绝掩盖后一项断言。
		q := laborFacts51(t)
		change(&q)
		if _, err := q.occupied(a, span); err == nil {
			t.Error(name, "仍被视为免占")
		}
	}
}

// invalidEvidence51 每次只破坏一个关联条件。
func invalidEvidence51() map[string]func(*ExitWork) {
	return map[string]func(*ExitWork){
		"换原件":  func(w *ExitWork) { w.Basis[0].RevisionID++ },
		"跨账":   func(w *ExitWork) { w.Basis[0].OriginBookID++ },
		"无核准":  func(w *ExitWork) { w.Basis = nil },
		"换段":   func(w *ExitWork) { w.Basis[0].SegmentID++ },
		"换引用":  func(w *ExitWork) { (*w.Segments[0].ExemptRef)++ },
		"改摘要":  func(w *ExitWork) { w.Basis[0].Digest = "other" },
		"普通缺额": func(w *ExitWork) { w.Segments[0].SeatExempt = false; w.Segments[0].ExemptRef = nil },
		"有实占":  func(w *ExitWork) { w.Seats = []*ent.HcmPerSeat{{SegmentNo: "s1", OccupancyKey: "o1", State: "USED"}} },
	}
}

// laborFacts51 只供内部规则核对，不向测试数据库预置任职或审批件。
func laborFacts51(t *testing.T) ExitWork {
	t.Helper()
	ref := int64(53)
	p := &ent.HcmPerSegment{ID: 19, TenantID: 1, OriginBookID: 1, RevisionID: 7, EmploymentID: 9, SegmentNo: "s1", Kind: "PRIMARY", OccupancyKey: "o1", QuotaKey: "q1", SeatExempt: true, ExemptRef: &ref}
	raw, err := normalizedSpec([]byte(`{"segmentNo":"s1","seatExempt":true,"exemptRef":53,"relation":"LABOR"}`))
	if err != nil {
		t.Fatal(err)
	}
	r := &ent.HcmPerBasis{TenantID: 1, OriginBookID: 1, SegmentID: p.ID, RevisionID: 7, Kind: "QUOTA", ObjectKey: "q1", Evidence: "approved", Facts: raw, Digest: digest(raw)}
	return ExitWork{Segments: []*ent.HcmPerSegment{p}, Basis: []*ent.HcmPerBasis{r}}
}

// TestPER0051ExemptPrimary 仅在同一工作为劳务且该段没有任何实际席位时才复核本人原因。
func TestPER0051ExemptPrimary(t *testing.T) {
	w := laborFacts51(t)
	p := w.Segments[0]
	j := &ent.HcmPerEmployment{ID: p.EmploymentID, TenantID: p.TenantID, RelationKind: "LABOR"}
	refs, err := w.exemptionRefs(j)
	if err != nil || len(refs) != 1 || refs[0] != *p.ExemptRef {
		t.Fatal("本人免占核准引用丢失", err)
	}
	j.RelationKind = "EMPLOYEE"
	if _, err = w.exemptionRefs(j); err == nil {
		t.Fatal("非劳务获准免占")
	}
	// 连同释放历史在内，任职原段均不得实际占用过。
	j.RelationKind = "LABOR"
	w.Seats = []*ent.HcmPerSeat{{SegmentID: &p.ID, State: "USED"}}
	if _, err = w.exemptionRefs(j); err == nil {
		t.Fatal("同段同时免占和实占")
	}
}
