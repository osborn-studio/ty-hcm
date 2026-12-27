// 跨公司名单只交真实日期、启用后主岗和实占。合成摘要不含卡号或证件原文。
package perstore

import (
	"reflect"
	"testing"

	"go-wind-admin/app/admin/service/internal/orgfacts"
	"go-wind-admin/app/admin/service/internal/per"
)

// openingUnit 代表预检已绑定原件、人员组及各行实际业务账套的结果。
func openingUnit() OpeningGroup {
	q := openingPair()
	q.Candidates = append(q.Candidates, "other2")
	p := OpeningProfile{Name: "name", Phone: "phone", Document: "doc", Card: "card"}
	a := OpeningRow{Origin: "J-0007", Person: "p", Area: openingAreas()[0], Number: "0007", Profile: p, Pay: "w1",
		HiredOn: "2021-04-05", TrialEnd: "2021-05-06", Enabled: "2026-01-01", Job: per.SeatNeed{Job: "one", Quota: "JA", FTE: "1"}}
	b := OpeningRow{Origin: "Y-A", Person: "p", Area: openingAreas()[1], Number: "A", Profile: p, Pay: "w2",
		HiredOn: "2024-02-29", Enabled: "2026-02-01", Job: per.SeatNeed{Job: "two", Quota: "YB", FTE: "0.5", Labor: true, Exempt: true, Reason: "approved"}}
	// 同一原件的主体、核准范围、实际经办及核对资格按版重验。
	f := OpeningBasis{Group: 5, Attempt: "attempt", Digest: "file", Facts: "v", Maker: q.Maker.Basis, Checker: q.Checker.Basis, Count: 2}
	return OpeningGroup{Review: q, Names: openingNames(), Rows: []OpeningRow{a, b}, Frozen: f, Current: f, Day: "2026-03-01",
		Complete: true, Limits: []per.SeatLimit{{Quota: "JA", Limit: 1, Version: 1, Period: orgfacts.Period{From: a.Enabled}}}}
}

// TestPER0060Activation 保留真实入职和过往试用日期，主岗与实际编制均从各自启用日开始。
func TestPER0060Activation(t *testing.T) {
	g := openingUnit()
	p, err := g.Plan()
	if err != nil || len(p.Create) != 2 || len(p.Occupy) != 1 || p.Add != g.Rows[0].Profile {
		t.Fatal("跨账组未按两职一人落岗", err)
	}
	// 逐家公司核原册与新任职的不同起点。
	for i, v := range p.Create {
		row := g.Rows[i]
		if v.Number != row.Number || v.HiredOn != row.HiredOn || v.TrialEnd != row.TrialEnd || v.Pay != row.Pay || v.Origin != row.Origin {
			t.Fatal("原册字段不一致")
		}
		if v.Job.Kind != "PRIMARY" || v.Job.Period != (orgfacts.Period{From: row.Enabled}) || v.Area != row.Area {
			t.Fatal("补造早期经历")
		}
	}
	if p.Occupy[0].Period != p.Create[0].Job.Period || p.Occupy[0].Job != "one" {
		t.Fatal("实占未按选择和期间核定")
	}
}

// rejectOpening 任何一行拒绝都不能留下其他行、共用资料或席位。
func rejectOpening(t *testing.T, change func(*OpeningGroup)) {
	t.Helper()
	g := openingUnit()
	change(&g)
	p, err := g.Plan()
	if err == nil || !reflect.DeepEqual(p, OpeningPlan{}) {
		t.Fatal("退组仍返回写入", err)
	}
}

// TestPER0060Binding 原册行、双人资格、范围和共用项不能在核对后替换。
func TestPER0060Binding(t *testing.T) {
	for _, change := range []func(*OpeningGroup){
		func(g *OpeningGroup) { g.Rows = g.Rows[:1] }, func(g *OpeningGroup) { g.Rows[1].Area.Company = "J" },
		func(g *OpeningGroup) { g.Rows[0].Origin = g.Rows[1].Origin }, func(g *OpeningGroup) { g.Rows[1].Person = "other" },
		func(g *OpeningGroup) { g.Rows[1].Profile.Card = "other" }, func(g *OpeningGroup) { g.Rows[1].Profile.Document = "other" },
		func(g *OpeningGroup) { g.Rows[1].Profile.Phone = "other" }, func(g *OpeningGroup) { g.Rows[1].Profile.Name = "other" },
		func(g *OpeningGroup) { g.Rows[0].HiredOn = "2026-02-29" }, func(g *OpeningGroup) { g.Rows[0].Enabled = "2020-01-01" },
		func(g *OpeningGroup) { g.Rows[1].Job.Reason = "" }, func(g *OpeningGroup) { g.Limits[0].Limit = 0 },
		// 下列反例检查重读与授权。
		func(g *OpeningGroup) { g.Current.Facts = "new" }, func(g *OpeningGroup) { g.Review.Maker.Basis = "new" },
		func(g *OpeningGroup) { g.Current.Attempt = "new" }, func(g *OpeningGroup) { g.Review.Checker.Basis = "new" },
		func(g *OpeningGroup) { g.Names.Proofs = nil }, func(g *OpeningGroup) { g.Complete = false },
		func(g *OpeningGroup) { g.Rows[0].Number = "" }, func(g *OpeningGroup) { g.Rows[0].Pay = "" },
	} {
		rejectOpening(t, change)
	}
}

// openingExisting 同一员工在甲已有任职及现卡，缺工资和证件。
func openingExisting(g *OpeningGroup) {
	g.Profile = g.Rows[0].Profile
	g.Profile.Document = ""
	g.Active = []OpeningWork{{Work: 11, Area: g.Rows[0].Area}}
	g.History = []StaffWork{{TenantID: 1, Root: "p", Company: "J", Number: "0007", Period: orgfacts.Period{From: "2026-01-01"}}}
}

// TestPER0060Fill 同组补甲公司、新录乙公司，均不覆盖既有工资卡或重建甲的工作。
func TestPER0060Fill(t *testing.T) {
	g := openingUnit()
	openingExisting(&g)
	p, err := g.Plan()
	if err != nil || len(p.Create) != 1 || p.Create[0].Area.Company != "Y" || len(p.Occupy) != 0 {
		t.Fatal("补缺重建工作或占编", err)
	}
	if p.Add != (OpeningProfile{Document: "doc"}) || len(p.Pay) != 1 || p.Pay[11] != "w1" {
		t.Fatal("应只补证件和工资")
	}
	// 仅补有缺项公司的资料，无需新增席位或造更早日期。
	g.Rows, g.Active[0].Pay = g.Rows[:1], "w1"
	g.Frozen.Count, g.Current.Count = 1, 1
	g.Rows[0].HiredOn, g.Rows[0].Enabled = "", ""
	p, err = g.Plan()
	if err != nil || len(p.Pay)+len(p.Create)+len(p.Occupy) != 0 || p.Add != (OpeningProfile{Document: "doc"}) {
		t.Fatal("误写现值", err)
	}
}

// TestPER0060Current 补录和跨公司新增都须与原档一致，现卡、姓名和原工号不能替换。
func TestPER0060Current(t *testing.T) {
	for _, change := range []func(*OpeningGroup){
		func(g *OpeningGroup) { g.Profile.Card = "other" }, func(g *OpeningGroup) { g.Profile.Name = "other" },
		func(g *OpeningGroup) { g.Active[0].Pay = "other" }, func(g *OpeningGroup) { g.History[0].Root = "other" },
		func(g *OpeningGroup) { g.History[0].Number = "7" }, func(g *OpeningGroup) { g.History = nil },
		func(g *OpeningGroup) { g.Active = nil }, func(g *OpeningGroup) { g.Active[0].Area.Book = 2 },
		func(g *OpeningGroup) { g.Active = append(g.Active, g.Active[0]) },
		func(g *OpeningGroup) {
			g.Active = append(g.Active, OpeningWork{Work: 12, Area: per.ActionArea{Book: 3, Company: "Q", Store: "C"}})
		},
	} {
		// 不能只核上传行而漏掉他司现职范围。
		rejectOpening(t, func(g *OpeningGroup) { openingExisting(g); change(g) })
	}
}

// TestPER0060OtherNumber 只有原册本人旧号才可补录，不能拿他人已离职的同号。
func TestPER0060OtherNumber(t *testing.T) {
	rejectOpening(t, func(g *OpeningGroup) {
		g.History = []StaffWork{{TenantID: 1, Company: "Y", Root: "other", Number: "A", Confirmed: true,
			Period: orgfacts.Period{From: "2020-02-01", Until: "2021-03-02"}}}
	})
}
