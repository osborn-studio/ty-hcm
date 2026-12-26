// 主岗调动仅输出前后两个主岗候选，编制与预约由锁内核对函数提供。
package directory

import (
	"errors"
	"reflect"
	"slices"
	"testing"

	"go-wind-admin/app/admin/service/internal/flow"
	"go-wind-admin/app/admin/service/internal/roles"
)

// moveApproval 用同一人同时具备接收和最终批准权限，两个动作各有实际记录。
func moveApproval(g MoveGuard, to MovePost, receive bool) MoveRoute {
	review := payReview()
	step := func(name string) MoveStep {
		node := payReview().Final
		node.NodeCode = name
		node.ScopeKey = to.Store
		return MoveStep{Case: g.Ref.Case, Revision: g.Ref.Revision, Company: to.Company, Store: to.Store, Actor: review.Approver, Node: node}
	}
	// 只按已完成的顺序生成测试证据。
	route := MoveRoute{Handler: review.Handler}
	if receive {
		route.Steps = append(route.Steps, step("RECEIVE"))
	}
	route.Steps = append(route.Steps, step("APPROVE"))
	return route
}

// primaryChange 以 16 日调店为例，17 日确认。公司和工作不变。
func primaryChange() (MoveGuard, PostMove) {
	g := confirmedMove()
	g.Ref.Kind, g.Ref.Day, g.Today = "MOVE", "2028-02-16", "2028-02-17"
	p := monthWork().Posts[0]
	old := MovePost{Job: g.Ref.Job, Company: "甲", Number: p.Number, Kind: p.Kind, Store: "原店", Department: "一部", Position: "前台", Grade: "一级", Terms: p.Terms, Share: p.Share, FTE: p.FTE, Quota: "原名额", Unit: "01"}
	old.Period.From = p.Period.From
	// 新岗同一天衔接，编制单位来自新店。
	next := old
	next.Quota = "新名额"
	next.Number, next.Store, next.Share, next.Unit, next.Period.From = "00002", "新店", "新份额", "02", g.Ref.Day
	return g, PostMove{Original: old, Target: next, Route: moveApproval(g, next, true), Recheck: func(FirstDay) error { return nil }}
}

// TestPER0044Stores 16 日核新岗，15 日原岗仍有效。审批与接收可由同一合格人依次办理。
func TestPER0044Stores(t *testing.T) {
	g, m := primaryChange()
	original := orgDigest(m.Original, m.Target)
	var facts FirstDay
	var impact MoveImpact
	m.Recheck = func(v FirstDay) error { facts = v; return nil }
	g.Check = func(v MoveImpact) error { impact = v; return nil }
	got, e := m.Primary(g)
	if e != nil || got.Last != "2028-02-15" || got.Before.Period.Until != g.Ref.Day || got.After != m.Target || got.After.Job != got.Before.Job {
		t.Fatal("前后岗未衔接", e)
	}
	// 首日必须重核新范围及原批准，不能因确认迟了一日而延后。
	if facts.Ref != g.Ref || facts.Original != m.Original || facts.Target != m.Target || facts.KeepSeat || impact.MoveRef != g.Ref || !impact.CutsParent {
		t.Fatal("缺新岗或冲突核验")
	}
	if orgDigest(m.Original, m.Target) != original {
		t.Fatal("候选修改原件")
	}
}

// denyPrimary 拒绝部分候选，调用前的两段不能被改写。
func denyPrimary(t *testing.T, g MoveGuard, m PostMove) {
	t.Helper()
	before := orgDigest(m.Original, m.Target)
	got, e := m.Primary(g)
	if e == nil || !reflect.DeepEqual(got, PrimaryChange{}) || before != orgDigest(m.Original, m.Target) {
		t.Error("未拒绝或返回半段")
	}
}

// TestPER0044Route 跨店只允许先接收再批准，逐步按同一修订和实际自然人校验。
func TestPER0044Route(t *testing.T) {
	for _, change := range []func(*MoveRoute){
		func(r *MoveRoute) { slices.Reverse(r.Steps) }, func(r *MoveRoute) { r.Steps = r.Steps[1:] },
		func(r *MoveRoute) { r.Steps = append(r.Steps, r.Steps[1]) }, func(r *MoveRoute) { r.Steps[0].Store = "外店" },
		func(r *MoveRoute) { r.Steps[1].Revision++ }, func(r *MoveRoute) { r.Steps[1].Case++ },
		func(r *MoveRoute) { r.Steps[0].Node.Candidates[0].AssigneeAllowed = false }, func(r *MoveRoute) { r.Steps[1].Actor.BindingID++ },
		func(r *MoveRoute) { r.Steps[0].Node.ScopeKey = "外店" }, func(r *MoveRoute) { r.Steps[1].Node.TenantID++ },
	} {
		g, m := primaryChange()
		change(&m.Route)
		denyPrimary(t, g, m)
	}
}

// TestPER0044Avoid 另一账号与提交人同一自然人，接收或审批都不允许。
func TestPER0044Avoid(t *testing.T) {
	for _, i := range []int{0, 1} {
		g, m := primaryChange()
		s := &m.Route.Steps[i]
		actor := flow.Actor{PersonKey: m.Route.Handler.PersonKey, MemberID: 22, BindingID: 51}
		s.Actor = actor
		s.Node.Candidates[0].Principal, s.Node.Candidates[0].Assignee = actor, actor
		if _, e := m.Primary(g); !errors.Is(e, roles.ErrForbidden) {
			t.Fatal("换号自审未拦截", e)
		}
	}
}

// TestPER0044Validate 任一组织、编制或期限不合法，均不得调整原岗。
func TestPER0044Validate(t *testing.T) {
	for _, change := range []func(*PostMove){
		func(m *PostMove) { m.Target.Job++ }, func(m *PostMove) { m.Target.Company = "别处" },
		func(m *PostMove) { m.Target.Number = m.Original.Number }, func(m *PostMove) { m.Original.Kind = "PART_TIME" },
		func(m *PostMove) { m.Target.Department = "" }, func(m *PostMove) { m.Target.Position = " " },
		func(m *PostMove) { m.Original.Period.From = m.Target.Period.From }, func(m *PostMove) { m.Target.Period.From = "2028-02-17" },
		func(m *PostMove) { m.Target.Unit = "" }, func(m *PostMove) { m.Target.Terms.Group = "未同单换组" },
		func(m *PostMove) { m.Recheck = nil }, func(m *PostMove) { m.Recheck = func(FirstDay) error { return roles.ErrConflict } },
	} {
		g, m := primaryChange()
		change(&m)
		denyPrimary(t, g, m)
	}
}

// TestPER0044Order 交换首单与后单的顺序，均要求从 0033 重读全量预约。
func TestPER0044Order(t *testing.T) {
	for _, kind := range []string{"MOVE", "PROMOTE"} {
		g, m := primaryChange()
		g.Ref.Kind = kind
		seen := false
		g.Check = func(v MoveImpact) error {
			if v.MoveRef != g.Ref || !v.CutsParent || v.GroupChange {
				t.Fatal("冲突查询范围错误")
			}
			seen = true
			return roles.ErrConflict
		}
		// 即使编制可用也不能漏查预约。
		denyPrimary(t, g, m)
		if !seen {
			t.Fatal("漏查预约", kind)
		}
	}
}

// promotionFixture 本店职级调整按批准选择分别核编制。
func promotionFixture(mode string) (MoveGuard, PostMove) {
	g, m := primaryChange()
	g.Ref.Kind = "PROMOTE"
	m.Target.Store, m.Target.Grade = m.Original.Store, "二级"
	switch mode {
	case "沿用":
		m.Target.Quota = m.Original.Quota
		m.Target.Unit, m.Target.Share = m.Original.Unit, m.Original.Share
	case "换岗":
		m.Target.Position = "店长"
	case "免占":
		m.Target.Unit, m.Target.Exempt = " ", true
	}
	// 本店不额外增设接收步骤。
	m.Route = moveApproval(g, m.Target, false)
	return g, m
}

// TestPER0044Seat 同店晋升保留原岗位时不重复占，换岗、占免切换需重新核对。
func TestPER0044Seat(t *testing.T) {
	for _, mode := range []string{"沿用", "换岗", "免占"} {
		g, m := promotionFixture(mode)
		if mode == "免占" {
			denyPrimary(t, g, m)
			m.Target.Unit = ""
		}
		// 复核入参与最终候选中的沿用标志必须相同。
		var facts FirstDay
		m.Recheck = func(v FirstDay) error { facts = v; return nil }
		got, e := m.Primary(g)
		if e != nil || got.KeepSeat != (mode == "沿用") || got.KeepSeat != facts.KeepSeat || got.After.Grade != "二级" {
			t.Fatal("编制口径", mode, e)
		}
	}
}

// TestPER0044Money 新工资组合同时校验原单审批人与金额版，禁止借其他审批人资格调整。
func TestPER0044Money(t *testing.T) {
	g, m := primaryChange()
	_, _, pay := groupReplacement(true)
	g.Ref.Day, m.Target.Period.From = pay.Next.Period.From, pay.Next.Period.From
	m.Target.Terms = pay.Next.Terms
	m.Pay = &pay
	var impact MoveImpact
	g.Check = func(v MoveImpact) error { impact = v; return nil }
	got, e := m.Primary(g)
	if e != nil || !impact.GroupChange || !impact.UnitChange || got.PayID != pay.Next.ID {
		t.Fatal("联动审批", e)
	}
	// 其他人持有一份有效审批，仍然不是本单最终审批者。
	step := &m.Route.Steps[1]
	step.Actor.PersonKey = "另一合格人"
	step.Node.Candidates[0].Principal, step.Node.Candidates[0].Assignee = step.Actor, step.Actor
	denyPrimary(t, g, m)
}

// firstOnly 由冲突入口记录首单，拒绝第二张预约。
func firstOnly(held *MoveImpact) func(MoveImpact) error {
	return func(v MoveImpact) error {
		if held.Case != 0 {
			return roles.ErrConflict
		}
		*held = v
		return nil
	}
}

// TestPER0044Second 单一预约核对接口先接受一张，再用相同的锁内结果拒绝第二张。
func TestPER0044Second(t *testing.T) {
	for _, order := range [][]string{{"MOVE", "PROMOTE"}, {"PROMOTE", "MOVE"}} {
		g, m := primaryChange()
		var held MoveImpact
		g.Check = firstOnly(&held)
		// 顺序反转仍须查第二张单，互斥结果由外部提供。
		g.Ref.Kind = order[0]
		if _, e := m.Primary(g); e != nil || held.Case == 0 || held.Kind != order[0] {
			t.Fatal("首单", e)
		}
		g.Ref.Kind, g.Ref.Case = order[1], g.Ref.Case+1
		m.Route = moveApproval(g, m.Target, true)
		denyPrimary(t, g, m)
	}
}

// TestPER0044Unrelated 同公司工资组合未变，不能捎带另一份无变化的待遇版本。
func TestPER0044Unrelated(t *testing.T) {
	g, m := primaryChange()
	_, _, pay := groupReplacement(false)
	g.Ref.Day, m.Target.Period.From = pay.Next.Period.From, pay.Next.Period.From
	pay.Change.After, pay.Next.Terms = m.Original.Terms, m.Original.Terms
	m.Pay = &pay
	denyPrimary(t, g, m)
}

// TestPER0044SameSeat 同店同岗时必须沿用相同名额和核准份额，岗位首日依旧重验。
func TestPER0044SameSeat(t *testing.T) {
	g, m := primaryChange()
	m.Target.Store = m.Original.Store
	m.Target.Quota = m.Original.Quota
	m.Route = moveApproval(g, m.Target, false)
	denyPrimary(t, g, m)
	m.Target.Unit = m.Original.Unit
	denyPrimary(t, g, m)
	m.Target.Share, m.Target.FTE = m.Original.Share, "0.75"
	denyPrimary(t, g, m)
	// 旧编制有效也不允许绕过组织复核。
	m.Target.FTE = m.Original.FTE
	m.Recheck = func(FirstDay) error { return roles.ErrConflict }
	denyPrimary(t, g, m)
}

// TestPER0044PayOrigin 同公司换组也不能拿缺少原版本的待遇参与联动。
func TestPER0044PayOrigin(t *testing.T) {
	g, m := primaryChange()
	_, _, pay := groupReplacement(false)
	g.Ref.Day, m.Target.Period.From = pay.Next.Period.From, pay.Next.Period.From
	m.Target.Terms, m.Pay = pay.Next.Terms, &pay
	if _, e := m.Primary(g); e != nil {
		t.Fatal("原待遇完整", e)
	}
	pay.Previous.Revision = 0
	denyPrimary(t, g, m)
}

// TestPER0044QuotaScope 各名额均从单位 01 开始，单位只在同一公司同一名额下唯一。
func TestPER0044QuotaScope(t *testing.T) {
	g, m := primaryChange()
	m.Target.Unit = m.Original.Unit
	m.Target.Quota = "新名额"
	got, e := m.Primary(g)
	if e != nil || got.KeepSeat || got.After.Quota != "新名额" || got.After.Unit != "01" {
		t.Fatal("不同名额可使用相同编号", e)
	}
	// 换岗复用同一名额下已占的单位仍冲突。
	m.Target.Quota = m.Original.Quota
	denyPrimary(t, g, m)
	m.Target.Quota = ""
	denyPrimary(t, g, m)
}
