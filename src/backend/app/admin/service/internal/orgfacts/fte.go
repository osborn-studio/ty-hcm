// 按实际任职份额计算时点全职当量，同一份额的支援记录不重复相加。
package orgfacts

import (
	"math/big"
	"strings"
)

// FTE 按原核准精度展示当量，不产生未经签认的折算结果。
type FTE struct {
	Period Period `json:"period"` // 任职变化划分的期间
	Value  string `json:"value"`  // 精确十进制值
}

// ftePeriods 每个任职边界单独计算，不把无权或缺失数据的期间填成零。
func ftePeriods(parts []Period, rows []Assignment) ([]FTE, error) {
	var result []FTE
	for _, p := range parts {
		amount, err := sumFTE(p, rows)
		if err != nil {
			return nil, err
		}
		if amount != "" {
			result = append(result, FTE{Period: p, Value: amount})
		}
	}
	return result, nil
}

// portion 同一雇佣下的一份批准额度和发放条件。
type portion struct {
	value                     *big.Int // 定点全职当量
	payGroup, payor, currency string   // 借调沿用原工资组、发薪方和币种
}

// sumFTE 不同雇佣可同时有相同份额代码，同一份额需核对全套核准条件。
func sumFTE(part Period, rows []Assignment) (string, error) {
	if !validLoans(part, rows) {
		return "", ErrConflict
	}
	shares := make(map[[2]string]portion)
	// 仅加载完整覆盖本次任职期间的份额。
	for _, a := range rows {
		if !a.Period.covers(part) {
			continue
		}
		if err := a.recordShare(shares); err != nil {
			return "", err
		}
	}
	if len(shares) == 0 {
		return "", nil
	}
	// 相同份额仅累计一次。
	total := new(big.Int)
	for _, s := range shares {
		total.Add(total, s.value)
	}
	return decimalText(total), nil
}

// validLoans 仅在同一获权期间能核到原任职时比对来源，不能扩大支援店统计。
func validLoans(part Period, rows []Assignment) bool {
	names := make(map[string]bool)
	shares := make(map[[2]string]bool)
	for _, r := range rows {
		if r.Kind != "SECONDMENT" && r.Period.covers(part) {
			names[r.Employment] = true
			shares[[2]string{r.Employment, r.Share}] = true
		}
	}
	// 支援使用原雇佣下已有的分配份额，顺序与原任职无关。
	for _, r := range rows {
		if r.Kind == "SECONDMENT" && r.Period.covers(part) && names[r.Employment] && !shares[[2]string{r.Employment, r.Share}] {
			return false
		}
	}
	return true
}

// recordShare 借调仅改变工作地和已批分摊，不补算一份全职当量。
func (a Assignment) recordShare(shares map[[2]string]portion) error {
	v, err := fixed(a.FTE)
	if err != nil {
		return err
	}
	key := [2]string{a.Employment, a.Share}
	if prev, ok := shares[key]; ok && !prev.same(a, v) {
		return ErrConflict
	}
	shares[key] = portion{v, a.PayGroup, a.Payor, a.Currency}
	return nil
}

// same 份额值与支付归属均须匹配。
func (p portion) same(a Assignment, v *big.Int) bool {
	return p.value.Cmp(v) == 0 && p.payGroup == a.PayGroup && p.payor == a.Payor && p.currency == a.Currency
}

// decimalText 只去除表示层无意义的尾零。
func decimalText(v *big.Int) string {
	s := new(big.Rat).SetFrac(v, big.NewInt(unit)).FloatString(8)
	return strings.TrimSuffix(strings.TrimRight(s, "0"), ".")
}
