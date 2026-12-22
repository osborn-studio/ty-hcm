// 服务端确认材料只用于逐项核验，不产生任职、支付或业务审批。
package orgfacts

import "testing"

// TestNoFacts 没有来源时明确待核，不将授权范围内缺数据误报为零人。
func TestNoFacts(t *testing.T) {
	report, err := Evaluate(month(), Bundle{})
	expect(t, err, nil)
	if !report.Pending || len(report.Parties) > 0 {
		t.Fatal("无依据的报告应标记为待核")
	}
	// 企业、账套、组织范围和期间必须来自服务端核验。
	_, err = Evaluate(Scope{}, Bundle{})
	expect(t, err, ErrInvalid)
}
