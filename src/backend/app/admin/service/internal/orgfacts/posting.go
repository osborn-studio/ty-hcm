// 账套汇总只读原核准结果，提供去重后的独立原币行，不产生二次核算或发薪动作。
package orgfacts

import (
	"cmp"
	"slices"
	"strings"
)

// Consolidate 以当前账套已获准引用的来源为边界，保留原主账套、原段及原币总额。
func Consolidate(scope Scope, rows []Posting) ([]Posting, error) {
	active, err := selectedRows(scope, rows)
	if err != nil {
		return nil, err
	}
	// 禁止未获批准的主账套或缺少原结果的行参与汇总。
	for _, r := range active {
		if err = r.valid(); err != nil {
			return nil, err
		}
	}
	return uniqueResults(active)
}

// valid 汇总不产生缺省币种或默认金额，允许已核准的冲回原额。
func (r Posting) valid() error {
	if r.PrimaryBookID <= 0 || !approved(r.Revision, r.Evidence) || !text(r.Result, 64) {
		return ErrMissing
	}
	if !text(r.Business, 64) || !text(r.Source, 64) || !currencyPattern.MatchString(r.Currency) {
		return ErrInvalid
	}
	_, err := fixed(strings.TrimPrefix(r.Amount, "-"))
	return err
}

// uniqueResults 同源业务段仅可重复引用完全一致的依据，区间冲突不得通过变换结果编号绕过。
func uniqueResults(rows []Posting) ([]Posting, error) {
	slices.SortFunc(rows, func(a, b Posting) int {
		return cmp.Or(cmp.Compare(a.Business, b.Business), cmp.Compare(a.Source, b.Source), cmp.Compare(a.Period.From, b.Period.From))
	})
	rows = slices.Compact(rows)
	// 相邻同一来源发生任何重叠都不能分别核算。
	for i := 1; i < len(rows); i++ {
		a, b := rows[i-1], rows[i]
		if a.Business == b.Business && a.Source == b.Source && a.Period.overlap(b.Period) {
			return nil, ErrConflict
		}
	}
	return rows, nil
}
