// 可见片的份额数量复用 per.Quantity 的定点语法与精度：缺值、非法值及与获权父段不一致都按受控缺版处理。
package directory

import (
	"strings"

	"go-wind-admin/app/admin/service/internal/per"
)

// checkQuantities 在汇总问题码之前核对数量：本段全职当量只规范化一次，缺值不补零、非法格式和精度不静默舍入，
// 再交由已获权父段比较。
func (c *payrollSlice) checkQuantities() {
	quantity := payrollQuantity(c.subject.segment.Fte)
	if quantity == "" {
		c.issue("MISSING_VERSION")
	}
	if c.parent != nil {
		c.checkParentTerms(quantity)
	}
}

// payrollQuantity 返回核准数量去掉无意义尾零后的数值原文，缺值或非法值返回空串。
func payrollQuantity(raw string) string {
	value, err := per.Quantity(raw)
	if err != nil {
		return ""
	}
	whole, frac, _ := strings.Cut(value, ".")
	// 定点语法已由 per.Quantity 保证，尾零不改变数值。
	if frac = strings.TrimRight(frac, "0"); frac != "" {
		return whole + "." + frac
	}
	return whole
}

// checkParentTerms 借调沿用原职份额：获权父段与子段的份额键、工资组、发薪方和币种按原文一致，数量按数值相等。
func (c *payrollSlice) checkParentTerms(quantity string) {
	child, parent := c.subject.segment, c.parent
	if child.ShareKey != parent.ShareKey || child.PayGroup != parent.PayGroup || child.PayorKey != parent.PayorKey || child.Currency != parent.Currency {
		c.issue("MISSING_VERSION")
		return
	}
	// 父段数量只规范化一次，须合法且与本段数值相等，等值小数按数值比较。
	if want := payrollQuantity(parent.Fte); want == "" || want != quantity {
		c.issue("MISSING_VERSION")
	}
}
