// 0048 在两侧工作的完整合成快照上检查原子提交的前置条件。
package directory

import (
	"errors"
	"reflect"
	"slices"
	"testing"
	"time"

	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/orgfacts"
	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/app/admin/service/internal/roles"
)

// companyMove 复用调动和工资批准件，原工作与待遇均无止日。
func companyMove() (MoveGuard, CompanyTransfer) {
	g, m := primaryChange()
	_, _, pay := groupReplacement(false)
	g.Ref.Kind, g.Ref.Target, g.Ref.Day = "TRANSFER", "乙", pay.Next.Period.From
	pay.Change.Kind, pay.Change.After.Payor = "TRANSFER", "乙"
	pay.Previous.Period.Until, pay.Next.Period.Until, pay.Basis.Period.Until = "", "", ""
	pay.Next.Terms = pay.Change.After
	// 新工作独立编号，沿用工资金额引用，不复制原公司授权。
	m.Target.Company, m.Target.Job, m.Target.Terms, m.Target.Period.From = "乙", 99, pay.Next.Terms, g.Ref.Day
	m.Pay, m.Route = &pay, moveApproval(g, m.Target, true)
	old := &ent.HcmPerEmployment{ID: g.Ref.Job, TenantID: 1, PersonID: 9, EmployerKey: "甲", EmploymentNo: "00009", ValidFrom: payrollTime(m.Original.Period.From)}
	target := TransferWork{Job: 99, Person: 9, Company: "乙", Employment: "00010", Period: orgfacts.Period{From: g.Ref.Day}, Status: "REGULAR", Relation: "FULL_TIME"}
	return g, CompanyTransfer{Jobs: []*ent.HcmPerEmployment{old}, Target: target, Main: m, Complete: true,
		Clock: TransferClock{At: payrollTime(g.Today), Source: "UTC", Target: "Asia/Shanghai"}, KnownRelation: per.IsKnownRelation,
		Side: func(MoveRef, string) error { return nil }, Number: func(ref MoveRef) (TransferNumber, error) {
			return TransferNumber{Ref: ref, Action: "RESERVED", HoldID: 601}, nil
		}}
}

// sidePost 只生成原工作附属段，免占不伪造单位。
func sidePost(n string) MovePost {
	_, m := primaryChange()
	p := m.Original
	p.Kind, p.Number, p.Share, p.Unit = "PART_TIME", n, "额"+n, "位"+n
	p.FTE = "0.25"
	return p
}

// TestPER0048Atomic 原公司与新公司以同一批准日交接，原岗和兼岗各退一次。
func TestPER0048Atomic(t *testing.T) {
	g, x := companyMove()
	part, free, closed := sidePost("03"), sidePost("04"), sidePost("05")
	free.Unit, free.Exempt = "", true
	closed.Period.Until = "2028-02-14"
	x.Other = []MovePost{part, free, closed}
	before := orgDigest(x.Jobs, x.Other, x.Main.Original)
	got, e := x.Plan(g)
	if e != nil || got.Ref != g.Ref || got.Source.Job != g.Ref.Job || got.Source.Period.Until != g.Ref.Day || got.Target != x.Target {
		t.Fatal("雇佣交接日期", e)
	}
	// 核对交接内容，并复查原输入在成功路径也没有被改写。
	checkTransferOutput(t, x, got, g)
	if before != orgDigest(x.Jobs, x.Other, x.Main.Original) || got.Number.Action != "RESERVED" || got.Number.Staff != "" {
		t.Fatal("提前写入或发号")
	}
}

// checkTransferOutput 不复制授权和原兼岗，不延长已经截止的岗位。
func checkTransferOutput(t *testing.T, x CompanyTransfer, got TransferPlan, g MoveGuard) {
	t.Helper()
	if got.RevokeJob != g.Ref.Job || got.Primary.Last != "2028-02-14" || got.Primary.KeepSeat || got.Primary.After.Job != 99 || got.Primary.PayID != 72 || got.PreviousPay != x.Main.Pay.Previous.ID {
		t.Fatal("主岗、撤权或待遇交接")
	}
	if !slices.Equal(got.Release, []MoveSeat{{Company: "甲", Quota: "原名额", Unit: "01"}, {Company: "甲", Quota: "原名额", Unit: "位03"}}) || len(got.Ended) != 2 || got.Ended[0].Period.Until != g.Ref.Day || got.Ended[1].Period.Until != g.Ref.Day {
		t.Fatal("重复退、漏退或延长兼岗")
	}
}

// rejectTransfer 每一阶段失败均不携带任何可单独使用的结束或接收候选。
func rejectTransfer(t *testing.T, g MoveGuard, x CompanyTransfer) {
	t.Helper()
	before := orgDigest(x.Jobs, x.Other, x.Main.Original, x.Main.Target)
	got, e := x.Plan(g)
	if e == nil || !reflect.DeepEqual(got, TransferPlan{}) || before != orgDigest(x.Jobs, x.Other, x.Main.Original, x.Main.Target) {
		t.Error("异动部分生效")
	}
}

// TestPER0048Scope 在雇佣、工号及冲突核查前核实两家公司。单侧撤权或缺漏阻断。
func TestPER0048Scope(t *testing.T) {
	for _, side := range []string{"甲", "乙"} {
		g, x := companyMove()
		var seen []string
		x.Side = deniedSide(t, g.Ref, side, &seen)
		// 不得以未获权的申请探测目标工号。
		x.Number = func(MoveRef) (TransferNumber, error) { t.Fatal("越权查询"); return TransferNumber{}, nil }
		if p, e := x.Plan(g); !errors.Is(e, roles.ErrForbidden) || !reflect.DeepEqual(p, TransferPlan{}) || !slices.Contains(seen, side) {
			t.Fatal("缺两侧重验", e)
		}
	}
}

// deniedSide 模拟锁内任一侧失权，并记录实际检查范围。
func deniedSide(t *testing.T, r MoveRef, side string, checked *[]string) func(MoveRef, string) error {
	return func(ref MoveRef, company string) error {
		*checked = append(*checked, company)
		if ref != r {
			t.Fatal("错单")
		}
		if company == side {
			return roles.ErrForbidden
		}
		return nil
	}
}

// TestPER0048Identity 两侧同公司、同工作、换人、当前工作不符或关单中一律整笔拒绝。
func TestPER0048Identity(t *testing.T) {
	for _, change := range []func(*CompanyTransfer){
		func(x *CompanyTransfer) { x.Target.Company = "甲" }, func(x *CompanyTransfer) { x.Target.Job = x.Jobs[0].ID },
		func(x *CompanyTransfer) { x.Target.Person++ }, func(x *CompanyTransfer) { x.Target.Period.From = "2028-02-16" },
		func(x *CompanyTransfer) { x.Target.Status = "未知" }, func(x *CompanyTransfer) { x.Target.Relation = "" },
		func(x *CompanyTransfer) { x.Jobs[0].ExitRef = &x.Target.Company }, func(x *CompanyTransfer) { x.Jobs[0].ValidFrom = payrollTime("2028-02-15") },
		func(x *CompanyTransfer) { x.Jobs[0].EmployerKey = "丙" }, func(x *CompanyTransfer) { x.Target.Employment = x.Jobs[0].EmploymentNo },
		func(x *CompanyTransfer) { x.Main.Target.Company = "丙" }, func(x *CompanyTransfer) { x.Side = nil },
		func(x *CompanyTransfer) { x.Complete = false }, func(x *CompanyTransfer) { x.Main.Pay = nil },
	} {
		// 每个反例都必须在全新的快照上拒绝。
		g, x := companyMove()
		change(&x)
		rejectTransfer(t, g, x)
	}
}

// TestPER0048Overlap 接收公司在职、跨日历史、未来及待确认离职均拦，前日已止与他司独立。
func TestPER0048Overlap(t *testing.T) {
	g, x := companyMove()
	other := &ent.HcmPerEmployment{ID: 51, TenantID: 1, PersonID: 9, EmployerKey: "乙", EmploymentNo: "00071", ValidFrom: payrollTime("2027-05-21")}
	x.Jobs = append(x.Jobs, other)
	rejectTransfer(t, g, x)
	end := payrollTime("2028-02-16")
	other.ValidUntil = &end
	rejectTransfer(t, g, x)
	// 与原工作并行的第三方雇佣保持不变。
	other.EmployerKey, other.ValidUntil = "丙", nil
	if got, e := x.Plan(g); e != nil || got.RevokeJob == other.ID || other.ValidUntil != nil {
		t.Fatal("误关旁支", e)
	}
	checkTransferBoundary(t, g, x, other)
}

// checkTransferBoundary 同公司未来工作不覆盖，原记录截至前日允许接续。
func checkTransferBoundary(t *testing.T, g MoveGuard, x CompanyTransfer, other *ent.HcmPerEmployment) {
	t.Helper()
	end := payrollTime("2028-02-16")
	other.EmployerKey, other.ValidFrom = "乙", payrollTime("2028-02-20")
	rejectTransfer(t, g, x)
	other.ValidFrom, other.ValidUntil = payrollTime("2027-05-21"), &end
	end = payrollTime(g.Ref.Day)
	if _, e := x.Plan(g); e != nil {
		t.Fatal("半开边界误判", e)
	}
}

// TestPER0048Basis 缺源待遇、源修订或待遇早于原工作，均不能生成可追溯的交接。
func TestPER0048Basis(t *testing.T) {
	for _, change := range []func(*CompanyTransfer){
		func(x *CompanyTransfer) { x.Main.Pay.Previous.ID = 0 }, func(x *CompanyTransfer) { x.Main.Pay.Previous.Revision = 0 },
		func(x *CompanyTransfer) { x.Main.Pay.Previous.Period.From = "2027-01-01" },
	} {
		g, x := companyMove()
		change(&x)
		rejectTransfer(t, g, x)
	}
}

// TestPER0048Leap 三月首日调入，闰年原雇佣及兼岗以二月二十九日为最后一天。
func TestPER0048Leap(t *testing.T) {
	g, x := companyMove()
	g.Ref.Day, g.Today = "2028-03-01", "2028-03-02"
	x.Clock.At = payrollTime(g.Today)
	x.Main.Target.Period.From, x.Target.Period.From = g.Ref.Day, g.Ref.Day
	x.Main.Pay.Next.Period.From, x.Main.Pay.Basis.Period.From = g.Ref.Day, g.Ref.Day
	x.Other = []MovePost{sidePost("03")}
	got, e := x.Plan(g)
	if e != nil || got.Primary.Last != "2028-02-29" || got.Source.Period.Until != g.Ref.Day || got.Ended[0].Period.Until != g.Ref.Day || got.Target.Period.From != g.Ref.Day {
		t.Fatal("闰日交接", e)
	}
}

// TestPER0048InvalidHistory 目标公司日期倒置不能当作合法的已结束历史。
func TestPER0048InvalidHistory(t *testing.T) {
	g, x := companyMove()
	until := payrollTime(g.Ref.Day)
	row := &ent.HcmPerEmployment{ID: 51, TenantID: 1, PersonID: 9, EmployerKey: "乙", EmploymentNo: "00071", ValidFrom: payrollTime("2028-02-21"), ValidUntil: &until}
	x.Jobs = append(x.Jobs, row)
	rejectTransfer(t, g, x)
}

// TestPER0048OwnSeat 原工作与新公司的单位、份额文本允许相同。
func TestPER0048OwnSeat(t *testing.T) {
	g, x := companyMove()
	from := x.Main.Original
	x.Main.Target.Quota, x.Main.Target.Unit, x.Main.Target.Share = from.Quota, from.Unit, from.Share
	part := sidePost("03")
	part.Unit, part.Quota = from.Unit, "第二名额"
	x.Other = []MovePost{part}
	got, e := x.Plan(g)
	if e != nil || len(got.Release) != 2 || !slices.Contains(got.Release, from.seat()) || !slices.Contains(got.Release, part.seat()) {
		t.Fatal("跨雇佣误拒或漏退", e)
	}
	// 同一工作中的同一占用仍然不能退两次。
	x.Other[0].Quota = from.Quota
	rejectTransfer(t, g, x)
}

// TestPER0048Relation 非空文本不是已核准的关系类别。
func TestPER0048Relation(t *testing.T) {
	g, x := companyMove()
	for _, kind := range []string{"TEMPORARY", "全职", "OTHER", "FULL_TIME "} {
		x.Target.Relation = kind
		rejectTransfer(t, g, x)
	}
}

// TestPER0048Zones 两店处于不同时区时，任何一侧仍是前一天都不能确认。
func TestPER0048Zones(t *testing.T) {
	for _, zones := range [][2]string{{"Asia/Shanghai", "America/Los_Angeles"}, {"America/Los_Angeles", "Asia/Shanghai"}} {
		g, x := companyMove()
		x.Clock = TransferClock{At: payrollTime(g.Ref.Day), Source: zones[0], Target: zones[1]}
		rejectTransfer(t, g, x)
		// 两家公司当地都进入生效日后，仍按原批准日切段。
		x.Clock.At = x.Clock.At.Add(8 * time.Hour)
		if got, e := x.Plan(g); e != nil || got.Source.Period.Until != g.Ref.Day || got.Target.Period.From != g.Ref.Day {
			t.Fatal("双方已到日", e)
		}
		x.Clock.Target = "Local"
		rejectTransfer(t, g, x)
	}
}

// TestPER0048KnownRelation 缺少 0046 核准定义不能放行，四类逐项交给同一接点。
func TestPER0048KnownRelation(t *testing.T) {
	g, x := companyMove()
	for _, v := range []string{"LABOR", "PART_TIME", "INTERN", "FULL_TIME"} {
		x.Target.Relation = v
		if _, e := x.Plan(g); e != nil {
			t.Error("已核准用工类型", v, e)
		}
	}
	x.KnownRelation = nil
	rejectTransfer(t, g, x)
}

// TestPER0048SharedRelation 本地条件即使放行，也不能越过共享的用工关系判断。
func TestPER0048SharedRelation(t *testing.T) {
	g, x := companyMove()
	x.KnownRelation = func(string) bool { return true }
	x.Target.Relation = "UNKNOWN"
	rejectTransfer(t, g, x)
}

// TestPER0048BothAhead 双方均已过午夜时，服务器的前一日不能延后原定生效。
func TestPER0048BothAhead(t *testing.T) {
	g, x := companyMove()
	g.Today = "2028-02-14"
	x.Clock = TransferClock{At: payrollTime(g.Today).Add(16 * time.Hour), Source: "Asia/Shanghai", Target: "Asia/Tokyo"}
	if plan, err := x.Plan(g); err != nil || plan.Source.Period.Until != g.Ref.Day {
		t.Fatal("双方已到期仍被第三个日期阻挡", err)
	}
}

// TestPER0048SameStore 同店换公司仅需终审，双方仍须核权，不能多走接收。
func TestPER0048SameStore(t *testing.T) {
	g, x := companyMove()
	x.Main.Target.Store = x.Main.Original.Store
	x.Main.Route = moveApproval(g, x.Main.Target, false)
	if _, err := x.Plan(g); err != nil {
		t.Fatal("同店换公司额外要求接收", err)
	}
	// 不能把非本单步骤混入审批链。
	x.Main.Route = moveApproval(g, x.Main.Target, true)
	rejectTransfer(t, g, x)
}

// TestPER0048ExecutionClock 锁内派发只认两侧已核主账各自的业务日，不能拿服务器日期替代。
func TestPER0048ExecutionClock(t *testing.T) {
	at := time.Date(2026, 12, 31, 16, 0, 0, 0, time.UTC)
	for _, zones := range [][2]string{{"Asia/Shanghai", "America/Los_Angeles"}, {"America/Los_Angeles", "Asia/Shanghai"}} {
		c := TransferClock{At: at, Source: zones[0], Target: zones[1]}
		if c.due("2027-01-01") || !c.due("2026-12-31") || c.due("") {
			t.Fatal("任一侧未到日、已到日或空日判断错误")
		}
	}
}
