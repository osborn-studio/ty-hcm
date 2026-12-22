// 全期责任依据从核准规则解算，缺任一职责不得从其他主体推定。
package per

import "go-wind-admin/app/admin/service/internal/orgfacts"

// CheckDutyCoverage 只分割本企业当前组织的变化日，不假定当前责任会延续。
func CheckDutyCoverage(a orgfacts.Assignment, rows []orgfacts.Rule) error {
	var bounds []orgfacts.Period
	for _, r := range rows {
		if r.TenantID == a.TenantID && r.OrgID == a.OrgID {
			bounds = append(bounds, r.Period)
		}
	}
	parts, err := timelineParts(a.Period, bounds)
	if err != nil {
		return err
	}
	// 对开放末段也执行同一份优先级规则。
	for _, part := range parts {
		if err = checkDutyPart(a, rows, part); err != nil {
			return err
		}
	}
	return nil
}

// checkDutyPart 职责由既有组织引擎逐项匹配。任职自身的三个事实必须相符。
func checkDutyPart(a orgfacts.Assignment, rows []orgfacts.Rule, part orgfacts.Period) error {
	p, err := finiteProbe(part)
	if err != nil {
		return err
	}
	scope := segmentScope(a, p)
	req := orgfacts.Request{OrgID: a.OrgID, Duties: []string{"EMPLOYER", "PAYOR", "WORKSITE", "OPERATOR", "DECLARANT", "LEGAL"},
		Match: orgfacts.Match{Employment: a.Employment, PayGroup: a.PayGroup, Worksite: a.Worksite}}
	chosen, err := orgfacts.Resolve(scope, req, rows)
	if err != nil {
		return err
	}
	// 每个切片已在全部规则边界处分开，内部不应再出现第二套责任。
	if len(chosen) != 1 {
		return orgfacts.ErrConflict
	}
	return matchResponsible(a, chosen[0].Rules)
}

// matchResponsible 按任职来源区分职责核对，不能从雇主直接推定发薪方。
func matchResponsible(a orgfacts.Assignment, rules []orgfacts.Rule) error {
	expected := map[string]string{"EMPLOYER": a.Employer, "PAYOR": a.Payor, "WORKSITE": a.Worksite}
	for _, r := range rules {
		if want, ok := expected[r.Duty]; ok && r.Party != want {
			return orgfacts.ErrConflict
		}
	}
	return nil
}
