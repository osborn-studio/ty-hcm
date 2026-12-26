// 跨公司仅消费工号、编制、在办事项的外部核准结果，不在此分配号码或预留名额。
package directory

import (
	"errors"
	"reflect"
	"testing"

	"go-wind-admin/app/admin/service/internal/roles"
)

// TestPER0048Number 接收公司历史号由 0030 查明，确认本人在目标公司的旧号无需新号余量。
func TestPER0048Number(t *testing.T) {
	g, x := companyMove()
	x.Number = func(ref MoveRef) (TransferNumber, error) {
		return TransferNumber{Ref: ref, Action: "REUSE", Staff: "00008"}, nil
	}
	got, e := x.Plan(g)
	if e != nil || got.Number.Staff != "00008" || got.Number.HoldID != 0 {
		t.Fatal("旧号前零丢失或误占新号", e)
	}
	// 同一结论必须对应本次原单、人员及公司。
	for _, n := range []TransferNumber{
		{Ref: g.Ref, Action: "REUSE"}, {Ref: g.Ref, Action: "REUSE", Staff: "00008", HoldID: 3},
		{Ref: g.Ref, Action: "RESERVED"}, {Ref: g.Ref, Action: "RESERVED", Staff: "J99999", HoldID: 4},
		{Ref: g.Ref, Action: "WAITING"}, {Ref: g.Ref, Action: "BLOCKED"}, {Ref: g.Ref, Action: "UNKNOWN"},
		{Ref: MoveRef{Target: "丙"}, Action: "REUSE", Staff: "00009"},
	} {
		x.Number = func(MoveRef) (TransferNumber, error) { return n, nil }
		rejectTransfer(t, g, x)
	}
}

// TestPER0048LastNumber 先受理单的预留不可跨单借用，号主待核、余额不足和无预留原样返回。
func TestPER0048LastNumber(t *testing.T) {
	g, x := companyMove()
	first := TransferNumber{Ref: g.Ref, Action: "RESERVED", HoldID: 99}
	x.Number = func(MoveRef) (TransferNumber, error) { return first, nil }
	if _, e := x.Plan(g); e != nil {
		t.Fatal("漏认本单预留", e)
	}
	g.Ref.Case++
	x.Main.Route = moveApproval(g, x.Main.Target, true)
	rejectTransfer(t, g, x)
	// 读回 0030/0031 提供的业务错误，不能退化为直接发号。
	for _, problem := range []error{errors.New("工号待核实"), errors.New("工号余量不足"), errors.New("缺预留")} {
		x.Number = func(MoveRef) (TransferNumber, error) { return TransferNumber{}, problem }
		if out, e := x.Plan(g); !errors.Is(e, problem) || !reflect.DeepEqual(out, TransferPlan{}) {
			t.Fatal("未保留失败原因", e)
		}
	}
	x.Number = nil
	rejectTransfer(t, g, x)
}

// TestPER0048Both 两侧在办、同日调薪、支援与共用资料统一交给 0033，拒绝后没有交接候选。
func TestPER0048Both(t *testing.T) {
	g, x := companyMove()
	seen := 0
	g.Check = func(v MoveImpact) error {
		if v.MoveRef != g.Ref || v.Company != "甲" || v.Target != "乙" || !v.CutsParent || !v.GroupChange || v.UnitChange || v.Until != "" {
			t.Fatal("冲突范围不完整")
		}
		seen++
		return roles.ErrConflict
	}
	// 冲突结果应直接阻断本单。
	rejectTransfer(t, g, x)
	if seen != 1 {
		t.Fatal("未在两侧共同核对")
	}
}

// TestPER0048Additional 原工作只核确有交集的兼岗，支援需已结束，未开始或重复占用不自动处理。
func TestPER0048Additional(t *testing.T) {
	g, x := companyMove()
	a, b := sidePost("03"), sidePost("04")
	for _, change := range []func(*MovePost){
		func(p *MovePost) { p.Kind = "SECONDMENT" }, func(p *MovePost) { p.Kind = "PRIMARY" }, func(p *MovePost) { p.Kind = "未知" },
		func(p *MovePost) { p.Period.From = g.Ref.Day }, func(p *MovePost) { p.Job++ }, func(p *MovePost) { p.Share = a.Share },
		func(p *MovePost) { p.Unit = x.Main.Original.Unit }, func(p *MovePost) { p.Unit = x.Main.Target.Unit }, func(p *MovePost) { p.Number = a.Number },
	} {
		x.Other = []MovePost{a, b}
		change(&x.Other[1])
		rejectTransfer(t, g, x)
	}
	// 早于生效日结束的支援不得续长或额外退占。
	b.Kind, b.Period.Until = "SECONDMENT", g.Ref.Day
	x.Other = []MovePost{b}
	if got, e := x.Plan(g); e != nil || len(got.Release) != 1 || len(got.Ended) != 0 {
		t.Fatal("支援清算错误", e)
	}
}

// TestPER0048Salary 换币种须重验本次审批和工资权限，编制失效也不关闭原工作。
func TestPER0048Salary(t *testing.T) {
	g, x := companyMove()
	r := x.Main.Pay
	amount := "123.56"
	r.Change.Amount, r.Change.After.Currency, r.Next.AmountID = &amount, "USD", 85
	r.Next.Terms, x.Main.Target.Terms = r.Change.After, r.Change.After
	r.Review = payReview()
	if got, e := x.Plan(g); e != nil || got.Primary.PayID != r.Next.ID || got.Primary.After.Terms.Currency != "USD" {
		t.Fatal("跨公司待遇组合", e)
	}
	// 各个晚期失败点返回同样的空候选。
	r.Review.FinalRights.Approve = false
	rejectTransfer(t, g, x)
	r.Review.FinalRights.Approve = true
	x.Main.Recheck = func(FirstDay) error { return roles.ErrConflict }
	rejectTransfer(t, g, x)
}
