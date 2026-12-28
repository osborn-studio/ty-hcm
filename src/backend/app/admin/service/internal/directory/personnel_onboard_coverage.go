// 与全期预检共享同一套岗位、名额、责任、日历和核算规则。
package directory

import (
	"go-wind-admin/app/admin/service/internal/orgfacts"
	"go-wind-admin/app/admin/service/internal/per"
)

// coverage 核准版本的适用期间必须覆盖首个开放任职段。
func (x *localEntry) coverage(person string) error {
	plan, err := x.organization()
	if err != nil {
		return err
	}
	links, err := x.bookLinks()
	if err != nil {
		return err
	}
	x.bookZone = moveBookZone(links, x.rows.Book)
	a := x.assignment(person)
	term := per.EmploymentWindow{Tenant: a.TenantID, Person: a.Person, Employer: a.Employer, Employment: a.Employment, Period: a.Period, Proof: a.Evidence}
	// 同一份批准件明确给出每种职责及唯一全额成本中心。
	b := x.segmentBasis(a, plan.Zone)
	p := per.CoveragePlan{Org: plan, Business: "HR", Books: links, Duties: x.duties(a), Terms: []per.EmploymentWindow{term}, Segments: []per.SegmentBasis{b}}
	return p.CheckEntry(func(rows []orgfacts.Assignment) bool {
		return len(rows) == 1 && rows[0].BookID == x.Actor.BookID && x.entryStore(x.body.Object) == x.body.Store
	})
}

// assignment 从预留段和实际落库行重建待检查事实。
func (x *localEntry) assignment(person string) orgfacts.Assignment {
	r := x.rows
	return orgfacts.Assignment{TenantID: uint32(r.Tenant), OrgID: uint32(r.OrgID), BookID: r.Book, Person: person, Employment: r.EmploymentNo, Segment: r.Segment, Kind: "PRIMARY",
		Share: r.Share, FTE: r.FTE, Employer: r.Company, Worksite: r.Worksite, Position: r.Position, Quota: r.Quota, Occupancy: r.Occupancy, PayGroup: r.PayGroup, Payor: r.Payor,
		Currency: r.Currency, Period: orgfacts.Period{From: x.proofRow.Arrival}, Revision: x.policyRow.RevisionNo, Evidence: r.Proof}
}

// segmentBasis 固定审批原件不能借给其他组织、段号或工资组。
func (x *localEntry) segmentBasis(a orgfacts.Assignment, zone string) per.SegmentBasis {
	p := x.proofRow
	base := orgfacts.Reference{TenantID: a.TenantID, OrgID: a.OrgID, Segment: a.Segment, Period: a.Period, Revision: a.Revision, Evidence: a.Evidence}
	pos, quota, group := base, base, base
	pos.Kind, pos.ID = "POSITION", a.Position
	quota.Kind, quota.ID, quota.Position, quota.Occupancy = "QUOTA", a.Quota, a.Position, a.Occupancy
	group.Kind, group.ID, group.Payor, group.Currency = "PAY_GROUP", a.PayGroup, a.Payor, a.Currency
	// 工作地日历、责任与成本均有确定的批准版本。
	c := orgfacts.Cost{TenantID: a.TenantID, OrgID: a.OrgID, Source: x.policyRow.PolicyKey, Object: a.Segment, Center: p.Center, Currency: a.Currency,
		Ratio: p.Ratio, Period: a.Period, Revision: a.Revision, Evidence: a.Evidence}
	cal := per.CalendarBasis{Worksite: a.Worksite, Calendar: p.Calendar, WorkZone: p.Zone, BusinessZone: zone, BookZone: x.team.Book.TimeZone, Period: a.Period, Revision: a.Revision, Proof: a.Evidence}
	return per.SegmentBasis{Assignment: a, References: []orgfacts.Reference{pos, quota, group}, Calendars: []per.CalendarBasis{cal}, Source: c.Source, Object: c.Object, Costs: []orgfacts.Cost{c}}
}

// duties 六类责任均来自明确批准的主体，不猜测默认归属。
func (x *localEntry) duties(a orgfacts.Assignment) []orgfacts.Rule {
	p := x.proofRow
	parties := []struct{ role, party string }{{"EMPLOYER", p.Company}, {"PAYOR", p.Payor}, {"WORKSITE", p.Worksite}, {"OPERATOR", p.Operator}, {"DECLARANT", p.Declarant}, {"LEGAL", p.Legal}}
	var rows []orgfacts.Rule
	for _, v := range parties {
		rows = append(rows, orgfacts.Rule{TenantID: a.TenantID, OrgID: a.OrgID, Duty: v.role, Party: v.party, Priority: 1, Period: a.Period, Revision: a.Revision, Evidence: a.Evidence})
	}
	return rows
}
