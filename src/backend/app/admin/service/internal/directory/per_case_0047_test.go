// 岗位、待遇和调薪权限均使用按单核实的合成依据。
package directory

import (
	"errors"
	"testing"
	"time"

	"go-wind-admin/app/admin/service/internal/flow"
	"go-wind-admin/app/admin/service/internal/roles"
)

// payApplication 提供金额原文用于本次校验，不能把原值带入执行结果或错误。
func payApplication() PayAmendment {
	terms := monthWork().Rates[0].Terms
	amount := "1250.60"
	return PayAmendment{Kind: "PAY", Before: terms, After: terms, Amount: &amount}
}

// TestPER0047Amount 工资用十进制原文，不转浮点、不把非法值舍入为有效金额。
func TestPER0047Amount(t *testing.T) {
	a := payApplication()
	for _, text := range []string{"0.01", "1", "99.9", "999999999.99"} {
		a.Amount = &text
		v, e := a.Difference()
		if e != nil || !v.NewAmount || v.UnitChange || v.GroupChange {
			t.Fatal("合法调薪", e)
		}
	}
	// 正式输入不接受隐式转换。
	for i, text := range []string{"", "0", "0.00", "-1", "+1", "1e5", "1.001", "1.000", "1000000000", " 1", ".10", "１", "1,000", "NaN"} {
		a.Amount = &text
		if v, e := a.Difference(); e == nil || v != (PayDifference{}) {
			t.Errorf("错误金额通过 %d", i)
		}
	}
}

// TestPER0047GroupOnly 同单位币种换组只能沿用，新金额需单独调薪。
func TestPER0047GroupOnly(t *testing.T) {
	a := payApplication()
	a.After.Group = "二组"
	if _, e := a.Difference(); e == nil {
		t.Fatal("调薪单夹带换组")
	}
	for _, kind := range []string{"MOVE", "TYPE", "TRANSFER"} {
		a.Kind = kind
		if _, e := a.Difference(); e == nil {
			t.Errorf("只换组夹带新金额 %s", kind)
		}
	}
	// 新旧组合未改变单位和币种，原金额不能被改写。
	a.Amount = nil
	if v, e := a.Difference(); e != nil || !v.GroupChange || v.UnitChange || v.NewAmount {
		t.Fatal("未沿用金额", e)
	}
}

// TestPER0047UnitCurrency 工资组的单位或币种改变必须同单换金额。
func TestPER0047UnitCurrency(t *testing.T) {
	for _, change := range []func(*PayTerms){
		func(p *PayTerms) { p.Unit = "小时" }, func(p *PayTerms) { p.Currency = "USD" }, func(p *PayTerms) { p.Unit, p.Currency = "小时", "USD" },
	} {
		a := payApplication()
		a.Kind, a.After.Group = "TYPE", "时薪组"
		change(&a.After)
		v, e := a.Difference()
		if e != nil || !v.NewAmount || !v.GroupChange || !v.UnitChange {
			t.Fatal("整组规则", e)
		}
		// 分开提交金额必须被拒绝。
		a.Amount = nil
		if _, e = a.Difference(); e == nil {
			t.Fatal("缺新金额仍通过")
		}
	}
}

// TestPER0047Source 原组和新组均来自完整核准组合，不能按名称猜缺失值。
func TestPER0047Source(t *testing.T) {
	for i, change := range []func(*PayAmendment){
		func(a *PayAmendment) { a.Before.Group = "" },
		func(a *PayAmendment) { a.After.Group = " " },
		func(a *PayAmendment) { a.After.Unit = "" },
		func(a *PayAmendment) { a.After.Payor = "" },
		func(a *PayAmendment) { a.Before.Currency = "cny" },
		func(a *PayAmendment) { a.After.Currency = "CN" },
		func(a *PayAmendment) { a.Kind = "SUPPORT" },
		func(a *PayAmendment) { a.Amount = nil },
	} {
		// 每次独立修改一个条件。
		a := payApplication()
		change(&a)
		if _, err := a.Difference(); err == nil {
			t.Errorf("错误核准组合 %d", i)
		}
	}
}

// payReview 原经办可看、可改、可办。原审批人只获前后读取与批准。
func payReview() SalaryReview {
	h := flow.Actor{MemberID: 1, BindingID: 2, PersonKey: "经办"}
	f := flow.Actor{MemberID: 3, BindingID: 4, PersonKey: "审批"}
	candidate := flow.Candidate{Principal: f, Assignee: f, PrincipalAllowed: true, AssigneeAllowed: true}
	node := flow.Resolution{TenantID: 1, BookID: 2, BusinessCode: "异动", NodeCode: "最终审批", ScopeKey: "原范围", At: time.Unix(1800000000, 0), OwnerKey: h.PersonKey, SubmitterKey: h.PersonKey, Candidates: []flow.Candidate{candidate}}
	// 0012 已按整份授权及全部受影响范围提供操作结果。
	final := SalaryRights{ReadBefore: true, ReadAfter: true, Approve: true}
	return SalaryReview{Subject: "本人", Handler: h, Current: h, Principal: f, Approver: f, Final: node, PrincipalRights: final, FinalRights: final,
		Handling: SalaryRights{ReadBefore: true, ReadAfter: true, Write: true, Handle: true}}
}

// TestPER0047Authority 录入、送审、批准、执行和重试分别核完整资格。
func TestPER0047Authority(t *testing.T) {
	for _, stage := range []string{"DRAFT", "SUBMIT", "APPROVE", "EXECUTE", "RESUME"} {
		r := payReview()
		if e := r.Check(stage); e != nil {
			t.Fatal(stage, e)
		}
		for _, change := range []func(*SalaryReview){
			func(r *SalaryReview) { r.Handling.ReadBefore = false }, func(r *SalaryReview) { r.Handling.Write = false },
			func(r *SalaryReview) { r.Handling.Handle = false }, func(r *SalaryReview) { r.Current.BindingID++ },
			func(r *SalaryReview) { r.Current.PersonKey = r.Subject },
		} {
			// 不允许换号代替原提交者。
			r = payReview()
			change(&r)
			if !errors.Is(r.Check(stage), roles.ErrForbidden) {
				t.Errorf("经办缺权 %s", stage)
			}
		}
	}
}

// TestPER0047Final 最终审批须看原额和新额，普通审批或仅接收均不足。
func TestPER0047Final(t *testing.T) {
	for _, stage := range []string{"SUBMIT", "APPROVE", "EXECUTE", "RESUME"} {
		for i, change := range []func(*SalaryReview){
			func(r *SalaryReview) { r.FinalRights.Approve = false }, func(r *SalaryReview) { r.FinalRights.ReadAfter = false },
			func(r *SalaryReview) { r.FinalRights.ReadBefore = false }, func(r *SalaryReview) { r.Approver.BindingID++ },
			func(r *SalaryReview) { r.Final.Candidates[0].AssigneeAllowed = false }, func(r *SalaryReview) { r.PrincipalRights.Approve = false },
			func(r *SalaryReview) { r.Subject = r.Approver.PersonKey }, func(r *SalaryReview) { r.Permanent = true },
		} {
			// 不能仅凭之前的审批结论在目前继续办理。
			r := payReview()
			change(&r)
			if !errors.Is(r.Check(stage), roles.ErrForbidden) {
				t.Errorf("审批缺权 %s/%d", stage, i)
			}
		}
	}
}

// proxyReview 以完整授权的在期代理作为最终审批人。
func proxyReview() SalaryReview {
	r := payReview()
	node := &r.Final
	delegate := flow.Actor{MemberID: 7, BindingID: 8, PersonKey: "代理"}
	c := &node.Candidates[0]
	c.Delegation = &flow.Delegation{TenantID: 1, BookID: 2, BusinessCode: node.BusinessCode, NodeCode: node.NodeCode, Scope: []string{node.ScopeKey}, Principal: r.Principal, Delegate: delegate, Approved: true, Start: node.At, End: node.At.Add(time.Hour)}
	c.Assignee, r.Approver = delegate, delegate
	return r
}

// TestPER0047Proxy 委托双方须分别具备完整审批资格，实际办理人不能换账号自审。
func TestPER0047Proxy(t *testing.T) {
	r := proxyReview()
	delegate := r.Approver
	c := &r.Final.Candidates[0]
	if e := r.Check("APPROVE"); e != nil {
		t.Fatal("代理", e)
	}
	r.PrincipalRights.ReadAfter = false
	if r.Check("APPROVE") == nil {
		t.Fatal("借委托补权")
	}
	// 改绑为经办本人且批准件和现时委托完全匹配，仍应拒绝。
	r.PrincipalRights.ReadAfter = true
	delegate.PersonKey = r.Handler.PersonKey
	c.Assignee, c.Delegation.Delegate, r.Approver = delegate, delegate, delegate
	if r.Check("APPROVE") == nil {
		t.Fatal("换号自审")
	}
}
