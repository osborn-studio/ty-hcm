// 核准主体必须与任职及工资组一致，人员异动不会由责任映射自动办理。
package orgfacts

import (
	"cmp"
	"slices"
)

// parties 已有任职按其实际条件解算，无样本组织仅回读不依赖个人条件的责任。
func (b Bundle) parties(s Scope, rows []Assignment) ([]Party, error) {
	var result []Party
	assigned := make(map[uint32]bool)
	for _, a := range rows {
		if err := CheckReferences(s, a, b.References); err != nil {
			return nil, err
		}
		parts, err := a.parties(s, b.Rules)
		if err != nil {
			return nil, err
		}
		result = append(result, parts...)
		assigned[a.OrgID] = true
	}
	// 缺少人员样本不应推断工资归属或抹去已确认的独立主体。
	pending, err := b.unassigned(s, assigned)
	if err != nil {
		return nil, err
	}
	result = append(result, pending...)
	slices.SortFunc(result, compareParty)
	return slices.Compact(result), nil
}

// compareParty 以组织、期间和职责为主序，消除受控输入排列对输出的影响。
func compareParty(a, b Party) int {
	return cmp.Or(cmp.Compare(a.OrgID, b.OrgID), cmp.Compare(a.From, b.From), cmp.Compare(a.Until, b.Until),
		cmp.Compare(a.Duty, b.Duty), cmp.Compare(a.Party, b.Party), cmp.Compare(a.Revision, b.Revision))
}

// parties 任职采用五项独立职责，每段分别匹配原雇佣、工资组、工作地。
func (a Assignment) parties(s Scope, rules []Rule) ([]Party, error) {
	s.Period = a.Period.clip(s.Period)
	q := Request{OrgID: a.OrgID, Match: Match{Employment: a.Employment, PayGroup: a.PayGroup, Worksite: a.Worksite},
		Duties: []string{"EMPLOYER", "PAYOR", "OPERATOR", "WORKSITE", "DECLARANT"}}
	parts, err := Resolve(s, q, rules)
	if err != nil {
		return nil, err
	}
	// 借调不可直接替换雇主、发薪方或未核准的实际工作地点。
	var result []Party
	expected := map[string]string{"EMPLOYER": a.Employer, "PAYOR": a.Payor, "WORKSITE": a.Worksite}
	for _, part := range parts {
		for _, r := range part.Rules {
			if key := expected[r.Duty]; key != "" && key != r.Party {
				return nil, ErrConflict
			}
			result = append(result, r.party(part.Period))
		}
	}
	return result, nil
}

// party 终端只展示获准的主体及生效版本，个人条件与证据不随统计下发。
func (r Rule) party(p Period) Party {
	return Party{OrgID: r.OrgID, Duty: r.Duty, Party: r.Party, From: p.From, Until: p.Until, Revision: r.Revision}
}

// unassigned 缺少个人任职时只展示无适用条件的已核准组织职责。
func (b Bundle) unassigned(s Scope, assigned map[uint32]bool) ([]Party, error) {
	var result []Party
	for _, id := range s.OrgIDs {
		if assigned[id] {
			continue
		}
		// 未生效和已失效的职责不可带入本次核验。
		for d := range b.generalDuties(s.TenantID, id) {
			q := Request{OrgID: id, Duties: []string{d}}
			rows, err := q.available(s, b.Rules)
			if err != nil {
				return nil, err
			}
			result = append(result, rows...)
		}
	}
	return result, nil
}

// generalDuties 组织级职责必须不附带个人适用条件。
func (b Bundle) generalDuties(tenant, org uint32) map[string]bool {
	duties := make(map[string]bool)
	for _, r := range b.Rules {
		if r.TenantID == tenant && r.OrgID == org && r.Match == (Match{}) {
			duties[r.Duty] = true
		}
	}
	return duties
}

// available 资料齐全的日期段可单独核对，不能为未核准期间补默认值。
func (q Request) available(s Scope, rules []Rule) ([]Party, error) {
	if !q.valid() {
		return nil, ErrInvalid
	}
	selected, periods, err := q.selectRules(s, rules)
	if err != nil {
		return nil, err
	}
	var rows []Party
	// 只输出明确存在的责任时段。
	for _, part := range s.Period.split(periods) {
		if !hasCover(part, periods) {
			continue
		}
		r, err := winner(q.Duties[0], part, selected)
		if err != nil {
			return nil, err
		}
		rows = append(rows, r.party(part))
	}
	return rows, nil
}
