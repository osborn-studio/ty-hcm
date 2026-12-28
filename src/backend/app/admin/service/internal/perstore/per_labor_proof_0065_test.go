// 按实际入职写入器生成的劳务免占依据复核，引用不能脱离本人任职段。
package perstore

import (
	"go-wind-admin/app/admin/service/internal/data/ent"
	"testing"
)

// TestPER0065LaborProof 从到岗批准件生成工资依据，拒绝替换密封说明和套用其他类型。
func TestPER0065LaborProof(t *testing.T) {
	p := payrollBasisEntryProof()
	p.Relation = "LABOR"
	ref, other := int64(42), int64(43)
	r := OnboardRows{Segment: p.Segment, ExemptRef: &ref}
	policy := &ent.HcmPerPolicy{Spec: payrollBasisJSON(t, p)}
	if err := r.ExemptBasis(policy); err != nil {
		t.Fatal(err)
	}
	f := payrollBasisNewFixture(t, p, policy.Spec, payrollBasisEntryOrigin())
	f.seg.SeatExempt, f.seg.ExemptRef = true, &ref
	if err := CheckPayrollBasis(f.job, f.seg, f.rows); err != nil {
		t.Fatal("原任职免占依据未通过工资核对", err)
	}
	// 对调说明或将旧正文标为其他类型，即使摘要未改也要拦截。
	f.seg.ExemptRef = &other
	payrollBasisExpectError(t, f)
	f.seg.ExemptRef = &ref
	f.rows[0].ProofSchema = "EXEMPT"
	payrollBasisExpectError(t, f)
}
