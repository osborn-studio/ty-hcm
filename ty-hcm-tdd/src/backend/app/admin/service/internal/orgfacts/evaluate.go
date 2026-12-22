// 对接服务端只读核准输入，服务层负责访问权、签认来源及企业时区转换。
package orgfacts

// Bundle 只允许从服务端独立核准的数据源构造，字段、版本和依据本身不代表获得审批权。
type Bundle struct {
	Rules       []Rule       `json:"rules"`       // 责任主体
	Costs       []Cost       `json:"costs"`       // 核准分摊行
	Assignments []Assignment `json:"assignments"` // 人员模块提供的任职段
	References  []Reference  `json:"references"`  // 岗位、名额和工资组依据
	Postings    []Posting    `json:"postings"`    // 核准核算结果引用
}

// Party 仅包含对应期间的主体，不包含人员和审批证据。
type Party struct {
	OrgID    uint32 `json:"orgId"`    // 核准组织
	Duty     string `json:"duty"`     // 单一职责
	Party    string `json:"party"`    // 主体稳定键
	From     string `json:"from"`     // 首个有效日
	Until    string `json:"until"`    // 首个失效日
	Revision int64  `json:"revision"` // 生效修订
}

// Report 只返回当前范围的核对结果，不产生支付和编制变动。
type Report struct {
	People      int     `json:"people"`      // 去重自然人数
	Employments int     `json:"employments"` // 去重雇佣数
	Segments    int     `json:"segments"`    // 去重任职段数
	Costs       int     `json:"costs"`       // 核准分摊行数
	Postings    int     `json:"postings"`    // 去重来源段数
	Parties     []Party `json:"parties"`     // 授权主体
	Pending     bool    `json:"pending"`     // 缺少来源，不应把计数解读为零
}

// Evaluate 仅依据服务端提供的有限核验区间和组织白名单。
func Evaluate(scope Scope, inputs Bundle) (Report, error) {
	// 先复核授权范围和任职来源。

	rows, err := visibleAssignments(scope, inputs.Assignments)
	if err != nil {
		return Report{}, err
	}
	counts, err := summarize(scope.Period, rows)
	if err != nil {
		return Report{}, err
	}
	parties, err := inputs.parties(scope, rows)
	if err != nil {
		return Report{}, err
	}
	// 所有引用通过后才能采用本次核算结果。
	costs, results, err := inputs.accounting(scope, rows)
	if err != nil {
		return Report{}, err
	}
	return Report{People: counts.People, Employments: counts.Employments, Segments: counts.Segments,
		Costs: costs, Postings: results, Parties: parties, Pending: counts.Pending || costs == 0 || results == 0}, nil
}

// accounting 任一核准来源未通过时，不能部分采用。
func (b Bundle) accounting(s Scope, rows []Assignment) (int, int, error) {
	n, err := validateCosts(s, b.Costs)
	if err != nil {
		return 0, 0, err
	}
	postings, err := Consolidate(s, b.Postings)
	if err != nil {
		return 0, 0, err
	}
	// 核算结果必须处于核准任职与原币种分摊范围内。
	for _, p := range postings {
		if err = p.coverage(s.Period, rows, b.Costs); err != nil {
			return 0, 0, err
		}
	}
	return n, len(postings), nil
}

// coverage 同一业务日内需要本组织、同币种的核准事实，禁止借其他账套名额和金额补足。
func (p Posting) coverage(query Period, rows []Assignment, costs []Cost) error {
	active := p.Period.clip(query)
	var assignments, shares []Period
	for _, r := range rows {
		if r.OrgID == p.OrgID && r.Currency == p.Currency {
			assignments = append(assignments, r.Period)
		}
	}
	// 成本中心之间可以并行，来源、归属及原币种必须一致。
	for _, c := range costs {
		if c.TenantID == p.TenantID && c.OrgID == p.OrgID && c.Source == p.Source && c.Currency == p.Currency {
			shares = append(shares, c.Period)
		}
	}
	if !active.coveredBy(assignments) || !active.coveredBy(shares) {
		return ErrMissing
	}
	return nil
}

// coveredBy 检查覆盖的并集，不能因某日缺少任职或责任来源而继续核算。
func (p Period) coveredBy(parts []Period) bool {
	for _, day := range p.split(parts) {
		if !hasCover(day, parts) {
			return false
		}
	}
	return true
}

// hasCover 判断是否有一项事实完整覆盖核验段。
func hasCover(part Period, periods []Period) bool {
	for _, p := range periods {
		if p.covers(part) {
			return true
		}
	}
	return false
}
