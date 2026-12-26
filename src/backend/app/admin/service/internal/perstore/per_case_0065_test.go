// 旧批准件只能按原用途解析，标识与正文不符时拒绝降级。
package perstore

import "testing"

// TestPER0065NestedEntry 调动接收段不得借入职证明字段，即使摘要已重新签过。
func TestPER0065NestedEntry(t *testing.T) {
	for _, axis := range []string{"TRANSFER", "SECONDMENT"} {
		f := payrollBasisNewTerm(t, axis)
		_, term := payrollBasisTerm(axis)
		term.Target.Attendance = "其他入职回执"
		f.payrollBasisReplaceFacts(t, term)
		payrollBasisExpectError(t, f)
	}
}

// TestPER0065ProofSchema 旧表没有标识和显式 LEGACY 允许，未知或异版标识一律不降级。
func TestPER0065ProofSchema(t *testing.T) {
	for _, f := range []*payrollBasisFixture{payrollBasisNewEntry(t), payrollBasisNewTerm(t, "TRANSFER")} {
		rows := make([]PayrollBasisVersion, len(f.rows))
		for i, r := range f.rows {
			rows[i] = PayrollBasisVersion{Row: r, Schema: "LEGACY"}
		}
		// 混合原始未标记与兼容默认值仍须逐行核准。
		rows[0].Schema = ""
		if err := CheckLegacyPayrollBasis(f.job, f.seg, rows); err != nil {
			t.Fatal("原批准记录", err)
		}
		for _, v := range []string{"legacy", "DIRECT", "OPENING", "MOVE", "LEGACY ", "V999"} {
			rows[0].Schema = v
			if err := CheckLegacyPayrollBasis(f.job, f.seg, rows); err == nil {
				t.Errorf("未核证明格式 %q", v)
			}
		}
	}
}
