// 以真实核算投影验证同日待遇与工资组合，同一份支援不重复计量。
package directory

import (
	"errors"
	"reflect"
	"testing"

	"go-wind-admin/app/admin/service/internal/roles"
)

// confirmedMove 模拟锁内已核准、到日确认的单份异动。由各例替换独立冲突检查。
func confirmedMove() MoveGuard {
	r := MoveRef{Tenant: 1, Job: 9007199254740993, Case: 17, Revision: 47, Kind: "PAY", Subject: "本人", Company: "甲", Segment: "00001", Day: "2028-02-15"}
	return MoveGuard{Ref: r, Today: "2028-02-16", Approved: true, Confirmed: true, Current: true, Authorized: true, Unlocked: true,
		Check: func(MoveImpact) error { return nil }}
}

// payReplacement 新金额及实际待遇与工作轴行号由服务端预先核实。
func payReplacement() PayRevision {
	old := monthWork().Rates[0]
	next := old
	next.ID, next.Revision, next.AmountID, next.Period.From = 72, 47, 81, "2028-02-15"
	axis := payAxis("PAY_BASIS", "72", 73, next.Period)
	axis.Revision = 47
	return PayRevision{Change: payApplication(), Previous: old, Next: next, Basis: axis, Review: payReview()}
}

// TestPER0047Support 支援中段调薪只切待遇与工作轴，切片由 0065 生成。
func TestPER0047Support(t *testing.T) {
	p := monthWork()
	additionalPost(&p, "SECONDMENT")
	before := orgDigest(p)
	got, e := p.ChangePay(confirmedMove(), payReplacement())
	if e != nil || len(got.Rates) != 2 || len(got.Axes) != 5 || !reflect.DeepEqual(got.Posts, p.Posts) || before != orgDigest(p) {
		t.Fatal("不应改岗位或原输入", e)
	}
	rows, e := got.Preview()
	if e != nil || len(rows) != 4 {
		t.Fatal("主岗和支援分别在调薪日切分", e)
	}
	checkSupportPay(t, rows, p)
}

// checkSupportPay 交叉核对原岗、支援的工资份额。
func checkSupportPay(t *testing.T, rows []PaySlice, p PayrollMonth) {
	t.Helper()
	// 迟办仍按批准日生效，原范围、份额和真实版本不变。
	for _, i := range []int{0, 2} {
		if rows[i].Period.Until != "2028-02-15" || rows[i+1].Period.From != "2028-02-15" || rows[i].PayID != p.Rates[0].ID || rows[i+1].PayID != 72 {
			t.Fatal("调薪边界")
		}
	}
	if rows[2].CountFTE || rows[3].CountPay || rows[2].Share != rows[0].Share {
		t.Fatal("支援重复计量")
	}
}

// TestPER0047Guard 未确认、锁期、权限和冲突未重新核清时不得生成候选。
func TestPER0047Guard(t *testing.T) {
	for i, change := range []func(*MoveGuard){
		func(g *MoveGuard) { g.Today = "2028-02-14" }, func(g *MoveGuard) { g.Approved = false }, func(g *MoveGuard) { g.Confirmed = false },
		func(g *MoveGuard) { g.Current = false }, func(g *MoveGuard) { g.Authorized = false }, func(g *MoveGuard) { g.Unlocked = false },
		func(g *MoveGuard) { g.Ref.Revision++ }, func(g *MoveGuard) { g.Ref.Job++ }, func(g *MoveGuard) { g.Ref.Subject = "另一人" },
		func(g *MoveGuard) { g.Check = nil }, func(g *MoveGuard) { g.Check = func(MoveImpact) error { return roles.ErrConflict } },
	} {
		// 每一项都应保留未改动的原工资版本。
		g := confirmedMove()
		change(&g)
		rejectPay(t, g, payReplacement(), i)
	}
}

// rejectPay 任一失败必须返回空候选，输入中所有期间原样保留。
func rejectPay(t *testing.T, g MoveGuard, r PayRevision, i int) {
	t.Helper()
	p := monthWork()
	original := orgDigest(p)
	got, e := p.ChangePay(g, r)
	if e == nil || !reflect.DeepEqual(got, PayrollMonth{}) || original != orgDigest(p) {
		t.Errorf("不应部分生效 %d", i)
	}
}

// TestPER0047BadVersion 原版本、变更日期、金额引用、工资组和审批不能分开生效。
func TestPER0047BadVersion(t *testing.T) {
	for i, change := range []func(*PayRevision){
		func(a *PayRevision) { a.Previous.AmountID++ }, func(a *PayRevision) { a.Next.AmountID = a.Previous.AmountID },
		func(a *PayRevision) { a.Next.Period.From = "2028-02-16" }, func(a *PayRevision) { a.Basis.Period.From = "2028-02-16" },
		func(a *PayRevision) { a.Next.Terms.Currency = "USD" }, func(a *PayRevision) { a.Basis.Value = "999" },
		func(a *PayRevision) { a.Basis.Revision++ }, func(a *PayRevision) { a.Review.FinalRights.Approve = false },
	} {
		// 续办重验原审批资格、原工作和绑定。
		r, g := payReplacement(), confirmedMove()
		g.Resume = true
		change(&r)
		rejectPay(t, g, r, i)
	}
}

// TestPER0047RightsFirst 新金额的权限被撤回时，不调用冲突检查也不生成任何切片。
func TestPER0047RightsFirst(t *testing.T) {
	g, r := confirmedMove(), payReplacement()
	g.Check = func(MoveImpact) error { t.Fatal("越权查冲突"); return nil }
	r.Review.Handling.Write = false
	_, e := monthWork().ChangePay(g, r)
	if !errors.Is(e, roles.ErrForbidden) {
		t.Fatal("无资格仍可续办", e)
	}
}

// groupReplacement 以同一张调动单同时核准新岗和待遇。
func groupReplacement(unit bool) (PayrollMonth, MoveGuard, PayRevision) {
	p, g, r := monthWork(), confirmedMove(), payReplacement()
	g.Ref.Kind, r.Change.Kind = "MOVE", "MOVE"
	r.Change.After.Group = "乙组"
	if unit {
		r.Change.After.Unit, r.Change.After.Currency = "小时", "USD"
	} else {
		r.Next.AmountID, r.Change.Amount, r.Review = r.Previous.AmountID, nil, SalaryReview{}
	}
	// 前后岗位同日衔接，工资组与核准组合对应。
	r.Next.Terms = r.Change.After
	p.Posts[0].Period.Until = g.Ref.Day
	post := monthPost(r.Next.Period, r.Next.Terms)
	post.ID, post.Number = 102, "00002"
	for i := range post.Sources {
		post.Sources[i].ID += 100
	}
	p.Posts = append(p.Posts, post)
	return p, g, r
}

// TestPER0047Joint 验证换组、单位和币种同日衔接，只有换组时沿用旧金额。
func TestPER0047Joint(t *testing.T) {
	for _, unit := range []bool{true, false} {
		p, g, r := groupReplacement(unit)
		var checked MoveImpact
		g.Check = func(v MoveImpact) error { checked = v; return nil }
		got, e := p.ChangePay(g, r)
		if e != nil || !checked.CutsParent || !checked.GroupChange || checked.NewAmount != unit || checked.UnitChange != unit {
			t.Fatal("未按实际差异核冲突", e)
		}
		// 只携带金额引用，按日核对实际版本与工资组合。
		rows, e := got.Preview()
		if e != nil || len(rows) != 2 || rows[0].Terms != r.Previous.Terms || rows[1].Terms != r.Next.Terms || got.Rates[1] != r.Next {
			t.Fatal("错配", e)
		}
		if rows[0].Period.Until != g.Ref.Day || rows[1].Period.From != g.Ref.Day || rows[1].PayID != r.Next.ID {
			t.Fatal("未同日生效")
		}
	}
}

// TestPER0047Break 不得在原岗错号、断档或重叠的情况下独立更新待遇。
func TestPER0047Break(t *testing.T) {
	for _, change := range []func(*PayrollMonth){
		func(p *PayrollMonth) { p.Posts[0].Period.Until = "2028-02-14" }, func(p *PayrollMonth) { p.Posts[0].Number = "00122" },
		func(p *PayrollMonth) { p.Posts[1].Period.From = "2028-02-16" }, func(p *PayrollMonth) { p.Posts[1].Terms.Group = "错误组" },
	} {
		p, g, r := groupReplacement(true)
		change(&p)
		original := orgDigest(p)
		if got, e := p.ChangePay(g, r); e == nil || !reflect.DeepEqual(got, PayrollMonth{}) || original != orgDigest(p) {
			t.Error("前岗与待遇未共同核对")
		}
	}
}

// TestPER0047SameTerms 同公司同组调店已生效，原工作上的调薪不应因主岗号变化被拒。
func TestPER0047SameTerms(t *testing.T) {
	p, _, _ := groupReplacement(false)
	g, r := confirmedMove(), payReplacement()
	next := monthPost(p.Posts[1].Period, r.Next.Terms)
	next.Number, next.ID = "00002", 102
	p.Posts[1] = next
	var checked MoveImpact
	g.Check = func(v MoveImpact) error { checked = v; return nil }
	// 0033 已重核无冲突，工资组合与工作均未变。
	got, e := p.ChangePay(g, r)
	if e != nil || checked.CutsParent || !checked.NewAmount || !reflect.DeepEqual(p.Posts, got.Posts) {
		t.Fatal("同组调店阻塞调薪", e)
	}
}
