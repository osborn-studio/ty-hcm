// 同一来源、组织及对象的分摊在所有生效边界按原币种核对。
package orgfacts

// costKey 不得借用其他组织或其他对象的分摊补足缺口。
type costKey struct {
	org            uint32 // 核准组织
	source, object string // 来源行和费用对象
}

// ValidateCosts 仅验证服务端为此范围核准的分摊行，不能作为发薪授权。
func ValidateCosts(scope Scope, rows []Cost) error {
	_, err := validateCosts(scope, rows)
	return err
}

// validateCosts 汇总已核验行数，校验失败时不返回局部统计。
func validateCosts(s Scope, rows []Cost) (int, error) {
	active, err := selectedRows(s, rows)
	if err != nil {
		return 0, err
	}
	groups := make(map[costKey][]Cost)
	for _, r := range active {
		if err = r.validate(); err != nil {
			return 0, err
		}
		k := costKey{r.OrgID, r.Source, r.Object}
		groups[k] = append(groups[k], r)
	}
	// 不同来源不得在总计上互相抵消。
	for _, group := range groups {
		if err = checkGroup(s.Period, group); err != nil {
			return 0, err
		}
	}
	return len(active), nil
}

// visible 先按已核权限裁剪，再校验期间。
func (s Scope) visible(tenant, org uint32, p Period) (bool, error) {
	if tenant == 0 || org == 0 {
		return false, ErrInvalid
	}
	if !s.allows(tenant, org) {
		return false, nil
	}
	if !p.valid() {
		return false, ErrInvalid
	}
	return s.Period.overlap(p), nil
}

// validate 仅使用有效依据、来源行、对象、中心及币种。
func (r Cost) validate() error {
	if !approved(r.Revision, r.Evidence) {
		return ErrMissing
	}
	if !text(r.Source, 64) || !text(r.Object, 64) || !text(r.Center, 64) || !currencyPattern.MatchString(r.Currency) {
		return ErrInvalid
	}
	return nil
}

// checkGroup 对各分摊起止日切分，同一中心每段只计一次。
func checkGroup(query Period, rows []Cost) error {
	periods := make([]Period, len(rows))
	for i, r := range rows {
		periods[i] = r.Period
	}
	// 分摊期间以实际存在的来源段为准。
	for _, p := range query.split(periods) {
		if err := checkShares(p, rows); err != nil {
			return err
		}
	}
	return nil
}

// shares 使用固定精度逐项核对同一期间的已批分摊。
type shares struct {
	currency string          // 本组原币种
	total    int64           // 比例累计
	seen     map[string]bool // 分摊中心
}

// checkShares 只在核准覆盖日内核对原币种的完整比例。
func checkShares(part Period, rows []Cost) error {
	sum := shares{seen: make(map[string]bool)}
	for _, r := range rows {
		if !r.Period.covers(part) {
			continue
		}
		if err := sum.add(r); err != nil {
			return err
		}
	}
	// 来源有分摊时比例必须严格等于一。
	if sum.currency != "" && sum.total != unit {
		return ErrConflict
	}
	return nil
}

// add 每次累加立即检查上限，避免溢出或错误容差。
func (s *shares) add(r Cost) error {
	if s.seen[r.Center] || s.currency != "" && s.currency != r.Currency {
		return ErrConflict
	}
	n, err := fixed(r.Ratio)
	if err != nil || !n.IsInt64() || n.Int64() > unit {
		return ErrInvalid
	}
	// 同一成本中心不得重复分摊。
	s.seen[r.Center], s.currency = true, r.Currency
	s.total += n.Int64()
	if s.total > unit {
		return ErrConflict
	}
	return nil
}
