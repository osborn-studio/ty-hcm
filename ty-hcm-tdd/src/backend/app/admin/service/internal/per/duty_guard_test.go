// 核对雇主、发薪方、实际工作地和其他独立责任的有效期间。
package per

import (
	"go-wind-admin/app/admin/service/internal/orgfacts"
	"testing"
)

// coverageDuties 每项职责都有当期核准凭据。
func coverageDuties(a orgfacts.Assignment) []orgfacts.Rule {
	var rules []orgfacts.Rule
	for duty, party := range map[string]string{"EMPLOYER": a.Employer, "PAYOR": a.Payor, "WORKSITE": a.Worksite, "OPERATOR": "operator", "DECLARANT": "declarant", "LEGAL": "legal"} {
		rules = append(rules, orgfacts.Rule{TenantID: a.TenantID, OrgID: a.OrgID, Duty: duty, Party: party, Priority: 2, Period: a.Period, Revision: 1, Evidence: "proof"})
	}
	return rules
}

// TestPERCoverageDuty 开放尾部缺失、指定工资组的未来发薪方变动及并列都应拒绝。
func TestPERCoverageDuty(t *testing.T) {
	a := coverageAssignment()
	rows := coverageDuties(a)
	if err := CheckDutyCoverage(a, rows); err != nil {
		t.Fatal(err)
	}
	// 更高优先级未来规则须覆盖原发薪条件。
	later := orgfacts.Rule{TenantID: 1, OrgID: a.OrgID, Duty: "PAYOR", Party: "different", Priority: 1, Period: orgfacts.Period{From: "2031-01-01"},
		Match: orgfacts.Match{PayGroup: a.PayGroup}, Revision: 2, Evidence: "later"}
	if CheckDutyCoverage(a, append(rows, later)) == nil {
		t.Fatal("未来发薪方冲突被漏检")
	}
	later.Priority, later.Party = 2, a.Payor
	if CheckDutyCoverage(a, append(rows, later)) == nil {
		t.Fatal("同级职责并列被漏检")
	}
	rows[0].Period.Until = "2029-01-01"
	if CheckDutyCoverage(a, rows) == nil {
		t.Fatal("开放尾部缺依据被漏检")
	}
}
