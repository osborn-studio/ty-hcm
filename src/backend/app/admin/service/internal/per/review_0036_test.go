// 代录、本人异议、改期及换图需要当次证据，照片结果本身没有批准权。
package per_test

import (
	"slices"
	"testing"
	"time"

	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/app/admin/service/internal/policy"
)

// proxy0036 事实时间、代录人及填写代由原单读取。
func proxy0036() per.ProxyRecord {
	return per.ProxyRecord{Subject: "employee", Clerk: "hr", Recorded: time.Unix(1000, 0), Reason: "NO_LOGIN", OwnerEpoch: 2, FillEpoch: 4, Edition: 3, Response: "UNCONFIRMED"}
}

// TestPER0036Proxy 未确认时可明示送审，不能到岗。本人认可后改动即失效。
func TestPER0036Proxy(t *testing.T) {
	p := proxy0036()
	if !p.CanSubmit() || p.Ready() || p.Label() != "本人未确认" {
		t.Fatal("未确认状态失真")
	}
	got, err := p.Decide(per.ProxyAction{Kind: "CONFIRM", Actor: p.Subject, Stage: "VERIFY"})
	if err != nil || !got.Ready() || got.Label() != "本人已确认" {
		t.Fatal("本人确认失败")
	}
	// 发生纠正后保留原代录史，确认结论回到待确认。
	next, err := got.Decide(per.ProxyAction{Kind: "EDIT", Stage: "RETURNED", Actor: p.Clerk})
	if err != nil || next.Ready() || !next.CanSubmit() || next.Recorded != p.Recorded || next.Edition != 4 {
		t.Fatal("改动继承原确认或改写代录史")
	}
	p.Reason = "OTHER"
	if p.CanSubmit() {
		t.Fatal("其他原因没有说明")
	}
	p.ReasonRef = 88
	if !p.CanSubmit() {
		t.Fatal("有说明仍被拒")
	}
}

// TestPER0036Witness 看得到到岗证件不等于能够当面核卡，必须具备完整的一份授权。
func TestPER0036Witness(t *testing.T) {
	c := sample12("inPerson", "confirmation", true)
	a := per.EntryRight{Request: c.req, Access: c.access, Grants: []policy.Grant{c.grant}, Matrix: per.InitialFieldMatrix()}
	p := proxy0036()
	v := per.ProxyAction{Kind: "WITNESS", Actor: c.req.Actor, Stage: "ARRIVAL", Right: a}
	if _, err := p.Decide(v); err == nil {
		t.Fatal("未逐项核对仍能确认")
	}
	// 逐项核实仍以完整资料授权为限。
	v.Checked = []string{"name", "phone", "identity.kind", "identity.number", "identity.photo", "bank.name", "bank.number", "bank.holder", "bank.photo"}
	if got, err := p.Decide(v); err != nil || !got.Ready() {
		t.Fatal("完整核对被拒", err)
	}
	v.Right.Matrix = nil
	if _, err := p.Decide(v); err == nil {
		t.Fatal("矩阵缺失仍能核实")
	}
	v.Right.Matrix = per.InitialFieldMatrix()
	delete(c.grant.Fields, "bank.number")
	if _, err := p.Decide(v); err == nil {
		t.Fatal("无卡权限可代查")
	}
}

// TestPER0036Dispute 当面记录不能替换本人异议。修改后本人重认，或核实无误本人认可。
func TestPER0036Dispute(t *testing.T) {
	p := proxy0036()
	d, err := p.Decide(per.ProxyAction{Kind: "DISPUTE", Actor: p.Subject, Stage: "PENDING", ReasonRef: 1})
	if err != nil || d.CanSubmit() || d.Ready() {
		t.Fatal("异议未阻断")
	}
	for _, a := range []per.ProxyAction{{Kind: "CONFIRM", Actor: p.Subject, Stage: "VERIFY"}, {Kind: "WITNESS", Actor: p.Clerk, Stage: "ARRIVAL"}, {Kind: "EDIT", Actor: p.Clerk, Stage: "PENDING"}, {Kind: "UPHOLD", Actor: p.Clerk, Stage: "VERIFY"}} {
		if _, err = d.Decide(a); err == nil {
			t.Fatal("异议被直接清除", a.Kind)
		}
	}
	// 纠正与核实无误都要本人重新认可。
	for _, kind := range []string{"EDIT", "UPHOLD"} {
		next, err := d.Decide(per.ProxyAction{Kind: kind, Actor: p.Clerk, Stage: "VERIFY", ReasonRef: 5})
		if err != nil || next.CanSubmit() || next.Ready() {
			t.Fatal("核实后未等本人认可")
		}
		yes, err := next.Decide(per.ProxyAction{Kind: "CONFIRM", Actor: p.Subject, Stage: "VERIFY"})
		if err != nil || !yes.CanSubmit() || !yes.Ready() {
			t.Fatal("本人重认无效")
		}
	}
}

// TestPER0063Recognize 纠正后本人可以重新表态，核对前不能再次确认。
func TestPER0063Recognize(t *testing.T) {
	q := per.DeskCase{Tenant: 1, Business: "PER", Kind: "ENTRY", Subject: "me", Stage: "VERIFY", ByHR: true}
	v := per.DeskAccess{Tenant: 1, Root: "me", Self: true, Current: true, Allowed: []string{"CONFIRM"}}
	for _, s := range []string{"CORRECTED", "UPHELD", "DISPUTED", "CONFIRMED"} {
		q.Response = s
		got, ok := q.MyEntry(v)
		if !ok || slices.Contains(got.Actions, "CONFIRM") != (s == "CORRECTED" || s == "UPHELD") {
			t.Fatal("重认步骤错误", s)
		}
	}
}

// TestPER0036Photo 错误卡必须退，有疑问必须人工查实；改期后对照实际证件有效期。
func TestPER0036Photo(t *testing.T) {
	v := per.EntryPhotoReview{Kind: "ID", State: "MATCH", Checked: true, Expires: "2028-06-25", Day: "2028-06-25"}
	if !v.Passed() {
		t.Fatal("有效期当天误拒")
	}
	v.Day = "2028-06-26"
	if v.Passed() {
		t.Fatal("改期未重新查有效期")
	}
	v.ReasonRef = 2
	if !v.Passed() {
		t.Fatal("有过期说明仍拒绝")
	}
	testCard0036(t, v.Day)
}

// testCard0036 识别有疑问时人工核实，真实他人卡即使有说明也拒绝。
func testCard0036(t *testing.T, day string) {
	t.Helper()
	for _, state := range []string{"DIFFERENT", "UNCLEAR", "NO_NAME", "UNAVAILABLE"} {
		r := per.EntryPhotoReview{Kind: "CARD", State: state, Day: day, Checked: true}
		if r.Passed() {
			t.Fatal("缺疑问说明")
		}
		r.ReasonRef = 1
		if r.Passed() != (state != "NO_NAME") {
			t.Fatal("无姓名卡须另核")
		}
		// 核实本人卡和已知他人卡必须得到不同结果。
		r.OwnerConfirmed = true
		if !r.Passed() {
			t.Fatal("已人工核实仍拒绝")
		}
		r.Foreign = true
		if r.Passed() {
			t.Fatal("允许真实他人卡")
		}
	}
}

// TestPER0036Invalidation 同一张卡联动，姓名改动重核持卡人。换图和换代均作废旧确认。
func TestPER0036Invalidation(t *testing.T) {
	for _, field := range []string{"name", "bank.name", "bank.photo", "bank.number", "bank.holder", "identity.photo", "phone"} {
		v, err := per.ChangedFields([]string{field})
		if err != nil || !v.ResetConfirmation || !slices.Contains(v.Review, field) {
			t.Fatal("漏重验", field)
		}
		card := field == "name" || len(field) > 5 && field[:5] == "bank."
		if slices.Contains(v.Review, "bank.holder") != card || v.RecheckName != (field == "name" || field == "identity.photo") {
			t.Fatal("影响范围错误", field)
		}
	}
	// 即使内容未动，经办、填写或资料换代都不能继续沿用。
	p := proxy0036()
	p.Response = "CONFIRMED"
	if !p.Current(2, 4, 3) || p.Current(3, 4, 3) || p.Current(2, 5, 3) || p.Current(2, 4, 4) {
		t.Fatal("换代继承旧证据")
	}
}
