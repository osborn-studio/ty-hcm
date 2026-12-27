// 复用完整组织、期间和成本样本，逐项核对新增的岗位及待遇来源。
package per

import (
	"testing"

	"go-wind-admin/app/admin/service/internal/orgfacts"
)

// jobVersions 同一任职的岗位和待遇可以分别换版。
func jobVersions() []StaffingVersion {
	a := coverageAssignment()
	v := StaffingVersion{Tenant: a.TenantID, Book: a.BookID, Org: a.OrgID, Employer: a.Employer, Worksite: a.Worksite,
		Segment: a.Segment, Period: a.Period, Kind: "POST", Position: a.Position, Quota: a.Quota, Policy: 1, Version: 2}
	wage := v
	wage.Kind, wage.Group, wage.Currency, wage.Unit, wage.AmountID = "PAY", a.PayGroup, a.Currency, "MONTH", 7
	return []StaffingVersion{v, wage}
}

// TestPER0032Sources 开放末段要求岗位和待遇各有唯一有效核准版，显式零仍按人计算。
func TestPER0032Sources(t *testing.T) {
	p := coverageProposal()
	p.Segments[0].Assignment.FTE = "0"
	versions := jobVersions()
	next := versions[0]
	next.Period.From, next.Version = "2028-03-01", 3
	versions[0].Period.Until = next.Period.From
	versions = append(versions, next)
	if err := p.CheckStaffing(versions); err != nil {
		t.Fatal(err)
	}
	// 成本、组织、责任或岗位条件缺一均须拦。
	p.Segments[0].Costs[0].Ratio = "0.99999999"
	if err := p.CheckStaffing(versions); err == nil {
		t.Fatal("绕过精确成本核验")
	}
}

// TestPER0032MissingSources 换账、错店、错误待遇和半段缺失不得视为完整。
func TestPER0032MissingSources(t *testing.T) {
	for _, change := range []func([]StaffingVersion){
		func(v []StaffingVersion) { v[0].Org++ }, func(v []StaffingVersion) { v[0].Position = "other" },
		func(v []StaffingVersion) { v[0].Quota = "other" }, func(v []StaffingVersion) { v[0].Policy = 0 },
		func(v []StaffingVersion) { v[1].Book++ }, func(v []StaffingVersion) { v[1].AmountID = 0 },
		func(v []StaffingVersion) { v[1].Group = "other" }, func(v []StaffingVersion) { v[1].Currency = "USD" },
		func(v []StaffingVersion) { v[1].Period = orgfacts.Period{From: "2028-02-02"} },
		func(v []StaffingVersion) { v[0].Period.Until = "2028-03-01" },
	} {
		// 每次从完整的两类依据中只改变一项。
		versions := jobVersions()
		change(versions)
		if coverageProposal().CheckStaffing(versions) == nil {
			t.Fatal("错误岗位或待遇仍通过")
		}
	}
	checkDuplicatePost(t)
}

// checkDuplicatePost 同一日存在两个相同的核准版也不能默认选择一份。
func checkDuplicatePost(t *testing.T) {
	t.Helper()
	v := jobVersions()
	if coverageProposal().CheckStaffing(append(v, v[0])) == nil {
		t.Fatal("重复核准版")
	}
}
