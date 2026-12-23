// 成本依据按中心去重，并以八位定点规则精确核对全额分摊。
package perstore

import (
	"errors"
	"math/big"

	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/orgfacts"
)

// checkCosts 汇总独立成本问题，缺少其他依据不影响成本问题码。
func (c *payrollCheck) checkCosts() {
	rows := c.items["COST"]
	// 没有任何成本行时，缺版与成本无效同时报告。
	if len(rows) == 0 {
		c.issues = append(c.issues, ErrPayrollMissing, ErrPayrollCost)
		return
	}
	// 合法比例的合计必须恰好为一，缺额或超额均归入成本问题码。
	if c.costTotal(rows).Cmp(big.NewRat(1, 1)) != 0 {
		c.issues = append(c.issues, ErrPayrollCost)
	}
}

// costTotal 逐中心累计通过核对的精确比例，非法行只记录问题不参与合计。
func (c *payrollCheck) costTotal(rows []*ent.HcmPerBasis) *big.Rat {
	total := new(big.Rat)
	seen := make(map[string]bool, len(rows))
	// 同一中心只累计一个规范比例。
	for _, row := range rows {
		value, err := c.costValue(row, seen)
		if err != nil {
			c.issues = append(c.issues, err)
			continue
		}
		total.Add(total, value)
	}
	return total
}

// costValue 核对中心引用及唯一性，通过后交给比例核对。
func (c *payrollCheck) costValue(row *ent.HcmPerBasis, seen map[string]bool) (*big.Rat, error) {
	proof, ok := c.proofs[row]
	if !ok {
		return nil, ErrPayrollCost
	}
	if row.ObjectKey == "" || proof.Center == "" || proof.Ratio == "" {
		return nil, errors.Join(ErrPayrollMissing, ErrPayrollCost)
	}
	if proof.Center != row.ObjectKey || !keys(proof.Center) {
		return nil, ErrPayrollCost
	}
	// 重复中心属于重叠；中心核对通过即登记，比例非法的同中心后续行同样按重叠报告。
	if seen[proof.Center] {
		return nil, errors.Join(ErrPayrollOverlap, ErrPayrollCost)
	}
	seen[proof.Center] = true
	return costRatio(proof.Ratio)
}

// costRatio 先按八位定点规则核对比例文本，再精确解析为有理数。
func costRatio(raw string) (*big.Rat, error) {
	if orgfacts.ValidateQuantity(raw) != nil {
		return nil, ErrPayrollCost
	}
	ratio, ok := new(big.Rat).SetString(raw)
	if !ok {
		return nil, ErrPayrollCost
	}
	return ratio, nil
}
