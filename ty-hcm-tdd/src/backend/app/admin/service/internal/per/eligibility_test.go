// 同一份真实来源的全期依据必须一起通过，任何单项缺失都不能形成可生效结果。
package per

import (
	"errors"
	"testing"

	"go-wind-admin/app/admin/service/internal/orgfacts"
)

// coverageProposal 开放雇佣、门店及三个独立核准引用。
func coverageProposal() CoveragePlan {
	a := coverageAssignment()
	r := orgfacts.Reference{TenantID: a.TenantID, OrgID: a.OrgID, Segment: a.Segment, Period: a.Period, Revision: 1, Evidence: "review"}
	pos, quota, group := r, r, r
	pos.Kind, pos.ID = "POSITION", a.Position
	quota.Kind, quota.ID, quota.Position, quota.Occupancy = "QUOTA", a.Quota, a.Position, a.Occupancy
	group.Kind, group.ID, group.Payor, group.Currency = "PAY_GROUP", a.PayGroup, a.Payor, a.Currency
	// 成本来源与对象都必须来自独立核准件。
	cost := orgfacts.Cost{TenantID: a.TenantID, OrgID: a.OrgID, Source: "origin", Object: "item", Center: "store", Currency: a.Currency,
		Ratio: "1", Period: a.Period, Revision: 1, Evidence: "review"}
	basis := SegmentBasis{Assignment: a, References: []orgfacts.Reference{pos, quota, group}, Calendars: []CalendarBasis{coverageCalendar()},
		Source: "origin", Object: "item", Costs: []orgfacts.Cost{cost}}
	return CoveragePlan{Org: coverageTree(), Business: "HR", Books: []BookLink{coverageLink()}, Duties: coverageDuties(a),
		Terms: []EmploymentWindow{coverageTerm()}, Segments: []SegmentBasis{basis}}
}

// TestPERCoverageProposal 同一人长期入职，必须完整核对未来各项依据。
func TestPERCoverageProposal(t *testing.T) {
	p := coverageProposal()
	if err := p.Check(); err != nil {
		t.Fatal(err)
	}
}

// TestPERCoverageRejectGaps 现时完整但未来条件变化，不能单凭当前切片通过。
func TestPERCoverageRejectGaps(t *testing.T) {
	for _, change := range []func(*CoveragePlan){
		func(p *CoveragePlan) { p.Terms[0].Period.From = "2028-01-31" },
		func(p *CoveragePlan) { p.Segments[0].References[1].Period.Until = "2029-01-01" },
		func(p *CoveragePlan) { p.Segments[0].Costs[0].Period.Until = "2029-01-01" },
		func(p *CoveragePlan) { p.Segments[0].Calendars[0].Period.Until = "2029-01-01" },
		func(p *CoveragePlan) { p.Duties[0].Period.Until = "2029-01-01" },
		func(p *CoveragePlan) { p.Books[0].Mapping.Purpose = "SUMMARY" },
		func(p *CoveragePlan) { p.Org = changedTree() },
	} {
		// 每种原因独立检查，避免其他失败掩盖问题。
		p := coverageProposal()
		change(&p)
		if p.Check() == nil {
			t.Error("缺失的依据被采用")
		}
	}
}

// TestPERCoverageWrongZone 不得用其他企业或工资账套的日历计算责任边界。
func TestPERCoverageWrongZone(t *testing.T) {
	p := coverageProposal()
	p.Segments[0].Calendars[0].BusinessZone = "UTC"
	if p.Check() == nil {
		t.Error("错误企业时区被采用")
	}
	p = coverageProposal()
	p.Segments[0].Calendars[0].BookZone = "UTC"
	if p.Check() == nil {
		t.Error("错误账套时区被采用")
	}
}

// TestPERCoverageUnapproved 账套只有编号而无版本、凭据，或成本行期间无效都应阻断。
func TestPERCoverageUnapproved(t *testing.T) {
	p := coverageProposal()
	p.Books[0].Revision = 0
	if p.Check() == nil {
		t.Error("缺少账套映射版本仍可核算")
	}
	p = coverageProposal()
	p.Books[0].Evidence = " "
	if p.Check() == nil {
		t.Error("缺少账套映射凭证仍可核算")
	}
	// 无效的分摊行不能通过过滤无交集记录绕过校验。
	p = coverageProposal()
	s := &p.Segments[0]
	bad := s.Costs[0]
	bad.Period.Until = bad.Period.From
	s.Costs = append(s.Costs, bad)
	if p.Check() == nil {
		t.Error("空期间分摊没有被拒绝")
	}
}

// TestPERCoverageRevoked 计算期间撤权不能披露缺口，授权端只能接触任职副本。
func TestPERCoverageRevoked(t *testing.T) {
	p := coverageProposal()
	p.Duties = nil
	calls := 0
	recheck := func(rows []orgfacts.Assignment) bool {
		calls++
		if len(rows) != 1 || rows[0].OrgID != 3 {
			t.Fatal("重新核权的组织范围被改变")
		}
		rows[0].OrgID = 33
		return calls == 1
	}
	// 对失败详情也需要复核当前授权。
	if err := p.CheckEntry(recheck); !errors.Is(err, orgfacts.ErrForbidden) || calls != 2 {
		t.Fatalf("撤权后仍返回缺口 %v", err)
	}
	if err := p.CheckEntry(nil); !errors.Is(err, orgfacts.ErrForbidden) {
		t.Fatal("无核权入口仍返回缺口")
	}
}

// TestPERCoverageTwoCenters 同一成本对象使用两个中心，差最后一位仍须拒绝。
func TestPERCoverageTwoCenters(t *testing.T) {
	p := coverageProposal()
	s := &p.Segments[0]
	second := s.Costs[0]
	second.Center, second.Ratio = "second", "0.66666667"
	s.Costs[0].Ratio = "0.33333333"
	s.Costs = append(s.Costs, second)
	if err := p.Check(); err != nil {
		t.Fatal(err)
	}
	// 合计高出或低于一亿分之一均不可采用。
	for _, v := range []string{"0.66666666", "0.66666668"} {
		s.Costs[1].Ratio = v
		if p.Check() == nil {
			t.Fatalf("成本合计错误仍通过 %s", v)
		}
	}
}
