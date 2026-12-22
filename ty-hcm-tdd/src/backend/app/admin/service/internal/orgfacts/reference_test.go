// 岗位、批准名额与工资组必须按具体任职段核准。
package orgfacts

import "testing"

// assignment 合成一个有独立人员、雇佣及任职依据的月度样本。
func assignment() Assignment {
	return Assignment{TenantID: 1, OrgID: 11, BookID: 9, Person: "person", Employment: "contract", Segment: "segment",
		Kind: "PRIMARY", Share: "base", FTE: "1", Employer: "company", Worksite: "site", Position: "position", Quota: "quota",
		Occupancy: "occupancy", PayGroup: "group", Payor: "issuer", Currency: "CNY", Period: month().Period, Revision: 1, Evidence: "approved"}
}

// refs 分别引用已核岗位、名额占用和工资组。
func refs(a Assignment) []Reference {
	base := Reference{TenantID: a.TenantID, OrgID: a.OrgID, Segment: a.Segment, Period: a.Period, Revision: 1, Evidence: "review"}
	pos, quota, group := base, base, base
	pos.Kind, pos.ID = "POSITION", a.Position
	quota.Kind, quota.ID, quota.Position, quota.Occupancy = "QUOTA", a.Quota, a.Position, a.Occupancy
	group.Kind, group.ID, group.Payor, group.Currency = "PAY_GROUP", a.PayGroup, a.Payor, a.Currency
	return []Reference{pos, quota, group}
}

// TestReferences 跨两个已批岗位版本连续覆盖，缺失一天或重叠时均阻断。
func TestReferences(t *testing.T) {
	a := assignment()
	rows := refs(a)
	next := rows[0]
	rows[0].Period.Until, next.Period.From, next.Revision = "2028-02-16", "2028-02-16", 2
	rows = append(rows, next)
	expect(t, CheckReferences(month(), a, rows), nil)
	rows[0].Period.Until = "2028-02-15"
	expect(t, CheckReferences(month(), a, rows), ErrMissing)
	rows[0].Period.Until = "2028-02-17"
	expect(t, CheckReferences(month(), a, rows), ErrConflict)
	// 只核验获权观察期间内的真实岗位版本。
	single := month()
	single.Period.Until = "2028-02-02"
	expect(t, CheckReferences(single, a, rows), nil)
}

// TestReferenceLimits 缺少对应审批、跨任职、跨企业组织及币种越界均禁止采用。
func TestReferenceLimits(t *testing.T) {
	a := assignment()
	for _, change := range []func([]Reference){
		func(r []Reference) { r[0].TenantID++ }, func(r []Reference) { r[0].OrgID++ }, func(r []Reference) { r[1].Evidence = "" },
		func(r []Reference) { r[1].Occupancy = "" }, func(r []Reference) { r[1].Position = "wrong" }, func(r []Reference) { r[2].Segment = "other" },
		func(r []Reference) { r[2].Currency = "USD" }, func(r []Reference) { r[2].Payor = "wrong" }, func(r []Reference) { r[2].Revision = 0 },
	} {
		rows := refs(a)
		change(rows)
		if CheckReferences(month(), a, rows) == nil {
			t.Fatal("错误采用无效引用")
		}
	}
	// 不能通过自带同企业的引用越过已核组织权限。
	a.OrgID = 99
	expect(t, CheckReferences(month(), a, refs(a)), ErrForbidden)
}
