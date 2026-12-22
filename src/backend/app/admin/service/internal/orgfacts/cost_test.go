// 同源、同对象、同期核准比例需精确为一。
package orgfacts

import "testing"

// cost 创建同一来源行的一项已批分摊。
func cost(center, ratio string) Cost {
	return Cost{TenantID: 1, OrgID: 11, Source: "line", Object: "expense", Center: center, Currency: "CNY", Ratio: ratio,
		Period: month().Period, Revision: 1, Evidence: "cost-approval"}
}

// TestCosts 以边界逐段校验，不能把不同组织、对象或币种拼成合计一。
func TestCosts(t *testing.T) {
	a, b := cost("A", "0.33333333"), cost("B", "0.66666667")
	b.Period.Until = "2028-02-16"
	c := b
	c.Center, c.Period.From, c.Period.Until = "C", b.Period.Until, month().Period.Until
	expect(t, ValidateCosts(month(), []Cost{a, b, c}), nil)
	c.Ratio = "0.66666666"
	expect(t, ValidateCosts(month(), []Cost{a, b, c}), ErrConflict)
	c.Ratio, c.Object = b.Ratio, "other"
	expect(t, ValidateCosts(month(), []Cost{a, b, c}), ErrConflict)
	// 两种币种或两个重复中心不能互相抵平。
	b.Period, b.Currency = a.Period, "USD"
	expect(t, ValidateCosts(month(), []Cost{a, b}), ErrConflict)
	b.Currency, b.Center = a.Currency, a.Center
	expect(t, ValidateCosts(month(), []Cost{a, b}), ErrConflict)
	b.Center, b.OrgID = "B", 12
	expect(t, ValidateCosts(month(), []Cost{a, b}), ErrConflict)
}

// TestCostPrecision 比例不得隐式舍入，未批资料不能充当有效份额。
func TestCostPrecision(t *testing.T) {
	for _, ratio := range []string{"", "-1", "0.123456789", "1e0", "1.01", "00.5", "1.", " 1"} {
		if ValidateCosts(month(), []Cost{cost("A", ratio)}) == nil {
			t.Fatalf("错误接受比例 %q", ratio)
		}
	}
	a := cost("A", "1")
	a.Evidence = ""
	expect(t, ValidateCosts(month(), []Cost{a}), ErrMissing)
	// 旧月份或无权限组织不影响本次核准。
	a.OrgID = 99
	expect(t, ValidateCosts(month(), []Cost{a, cost("B", "1.0")}), nil)
}
