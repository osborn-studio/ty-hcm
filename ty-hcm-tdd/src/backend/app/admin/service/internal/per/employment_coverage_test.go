// 复核完整雇佣期的任职，不裁剪为当前可见月份。
package per

import (
	"go-wind-admin/app/admin/service/internal/orgfacts"
	"testing"
)

// coverageAssignment 完整的主职，二月一日起长期。
func coverageAssignment() orgfacts.Assignment {
	return orgfacts.Assignment{TenantID: 1, OrgID: 3, BookID: 7, Person: "P", Employment: "E", Segment: "S", Kind: "PRIMARY",
		Share: "A", FTE: "1.0", Employer: "co", Worksite: "store", Position: "pos", Quota: "Q", Occupancy: "O",
		PayGroup: "W", Payor: "co", Currency: "CNY", Period: orgfacts.Period{From: "2028-02-01"}, Revision: 1, Evidence: "proof"}
}

// coverageTerm 单一真实雇主的核准关系。
func coverageTerm() EmploymentWindow {
	a := coverageAssignment()
	return EmploymentWindow{Tenant: a.TenantID, Person: a.Person, Employer: a.Employer, Employment: a.Employment, Period: a.Period, Proof: "first"}
}

// TestPERCoverageEmployment 主职相接才允许换店，主职不能空一天或多一天。
func TestPERCoverageEmployment(t *testing.T) {
	term := coverageTerm()
	a, b := coverageAssignment(), coverageAssignment()
	a.Period.Until = "2028-02-16"
	b.Segment, b.OrgID = "S2", 4
	// 截止日是新版生效首日。
	for _, day := range []string{"2028-02-15", "2028-02-16", "2028-02-17"} {
		b.Period.From = day
		err := CheckEmploymentTimeline([]EmploymentWindow{term}, []orgfacts.Assignment{b, a})
		if (err == nil) != (day == "2028-02-16") {
			t.Fatalf("主职切换 %s 判定异常 %v", day, err)
		}
	}
	a.Period.Until = "2028-03-01"
	if CheckEmploymentTimeline([]EmploymentWindow{term}, []orgfacts.Assignment{a}) == nil {
		t.Fatal("只覆盖一个月不足以核准开放关系")
	}
}

// TestPERCoverageParallel 同一雇主须有两份不同的平行合同核准凭据。
func TestPERCoverageParallel(t *testing.T) {
	a, b := coverageAssignment(), coverageAssignment()
	b.Employment, b.Segment = "E2", "S2"
	x, y := coverageTerm(), coverageTerm()
	y.Employment = b.Employment
	check := func(want bool) {
		t.Helper()
		err := CheckEmploymentTimeline([]EmploymentWindow{x, y}, []orgfacts.Assignment{b, a})
		if (err == nil) != want {
			t.Fatalf("平行依据判定不符 %v", err)
		}
	}
	check(false)
	// 两份独立凭据均已核准才可相交。
	x.Parallel, y.Parallel = true, true
	check(false)
	y.Proof = "second"
	check(true)
	y.Employer, b.Employer, y.Parallel = "other", "other", false
	check(true)
}

// TestPERCoverageShare 支援只引用有效原份额，跨店不新生一份工资条件。
func TestPERCoverageShare(t *testing.T) {
	a, b := coverageAssignment(), coverageAssignment()
	b.Segment, b.Kind, b.OrgID = "loan", "SECONDMENT", 5
	b.Period.From = "2029-02-01"
	b.FTE = "1.00000000"
	if err := CheckEmploymentTimeline([]EmploymentWindow{coverageTerm()}, []orgfacts.Assignment{b, a}); err != nil {
		t.Fatal(err)
	}
	// 任一条件变化都不能把支援行当成原份额。
	for _, field := range []*string{&b.Share, &b.PayGroup, &b.Currency, &b.Payor, &b.FTE} {
		old := *field
		*field = "2"
		if CheckEmploymentTimeline([]EmploymentWindow{coverageTerm()}, []orgfacts.Assignment{a, b}) == nil {
			t.Fatal("不一致的借调仍可采用")
		}
		*field = old
	}
	checkPartTime(t, a, b)
}

// checkPartTime 独立兼职不能复用主职份额。
func checkPartTime(t *testing.T, a, b orgfacts.Assignment) {
	t.Helper()
	b.Kind = "PART_TIME"
	if CheckEmploymentTimeline([]EmploymentWindow{coverageTerm()}, []orgfacts.Assignment{a, b}) == nil {
		t.Fatal("兼职不能复用主职份额")
	}
}

// TestPERCoverageSegmentIdentity 同一永久段号不得分配给两个前后相接的主职。
func TestPERCoverageSegmentIdentity(t *testing.T) {
	a, b := coverageAssignment(), coverageAssignment()
	a.Period.Until, b.Period.From = "2028-03-01", "2028-03-01"
	if CheckEmploymentTimeline([]EmploymentWindow{coverageTerm()}, []orgfacts.Assignment{a, b}) == nil {
		t.Fatal("同段号被两次采用")
	}
}
