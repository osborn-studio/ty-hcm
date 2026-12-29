// 覆盖门店进度、待办重派及本人视角，禁止把组织待办或内部核对结果带给本人。
package per

import (
	"slices"
	"testing"
)

// deskFixture 只构造权限层本次核验过的展示许可。
func deskFixture(stage string) (DeskCase, DeskAccess) {
	q := DeskCase{Tenant: 1, Business: "PER", Kind: "ENTRY", Stage: stage, Subject: "本人"}
	v := DeskAccess{Tenant: 1, Root: "经办", Current: true}
	return q, v
}

// TestPER0063Entry 按 6.6 的全部基础进度核验当前页签、等待方和下一步。
func TestPER0063Entry(t *testing.T) {
	cases := [][4]string{
		{"DRAFT", "待发起", "经办 HR", "继续填写"},
		{"FILL", "等员工", "员工本人", "填写资料"},
		{"VERIFY", "等 HR 核验", "经办 HR", "核验资料"},
		{"SUPPLEMENT", "等员工", "员工本人", "补交或确认"},
		{"RETURNED", "等 HR 核验", "经办 HR", "修改或请本人补交"},
		{"ARRIVAL", "待到岗", "到岗确认人", "查验到岗"},
		{"FAILED", "待到岗", "独立处置人", "核实后继续或终止"},
		{"DATE_PENDING", "审批中", "系统", "核查改期结果"},
		{"DATE_FAILED", "审批中", "独立处置人", "核实后继续或终止改期"},
		{"APPLIED", "已入职", "没有", "查看"},
		{"CANCELLED", "已取消", "没有", "查看或重新填写"},
	}
	// 每个进度都要有独立的下一步提示。
	for _, c := range cases {
		checkDeskState(t, "ENTRY", c)
	}
}

// checkDeskState 只核对展示，不依赖旧路由及旧按钮。
func checkDeskState(t *testing.T, kind string, c [4]string) {
	t.Helper()
	q, v := deskFixture(c[0])
	q.Kind = kind
	p, ok := q.Progress(v)
	if !ok || p.Tab != c[1] || p.Waiting != c[2] || p.Next != c[3] || p.Label == "" {
		t.Fatal(c, p, ok)
	}
}

// TestPER0063Branches 异动和离职只列真实进度，退回和撤回回待提交。
func TestPER0063Branches(t *testing.T) {
	for _, kind := range []string{"MOVE", "EXIT"} {
		for _, state := range []string{"DRAFT", "RETURNED", "WITHDRAWN"} {
			checkDeskState(t, kind, [4]string{state, "待提交", "经办 HR", "修改后提交"})
		}
		checkDeskState(t, kind, [4]string{"FAILED", "没办成", "独立处置人", "核实后继续或终止"})
	}
	// 已过末日仍待确认，未收到结果不提前展示已离职。
	checkDeskState(t, "MOVE", [4]string{"READY", "待生效", "生效确认人", "确认生效"})
	checkDeskState(t, "MOVE", [4]string{"APPLIED", "已生效", "没有", "查看"})
	checkDeskState(t, "EXIT", [4]string{"READY", "待离职", "离职确认人", "确认离职"})
	checkDeskState(t, "EXIT", [4]string{"APPLIED", "已离职", "没有", "查看"})
}

// TestPER0063Acting 代录与代理是两种事实，处理意见只按本次权限重读。
func TestPER0063Acting(t *testing.T) {
	q, v := deskFixture("SUPPLEMENT")
	q.ByHR, q.Response = true, "DISPUTED"
	q.Detail = DeskDetail{Missing: "证件", Difference: "日期不符", Reason: "重拍", Opinion: "退回", Duplicate: "同名待核"}
	v.ShowDetail, v.Principal = true, "原审批人"
	p, ok := q.Progress(v)
	if !ok || p.Tab != "等 HR 核验" || p.Waiting != "经办 HR" || p.Fill != "HR 代录，本人说有误" || p.ActingFor != "原审批人" {
		t.Fatal(p)
	}
	if p.Detail != q.Detail {
		t.Fatal("遗漏核验差异", p.Detail)
	}
	// 无权看明细时保留可见进度，本人资格优先于受托，防止沿用上次的意见。
	v.ShowDetail, v.Direct = false, true
	p, ok = q.Progress(v)
	if !ok || p.ActingFor != "" || p.Detail != (DeskDetail{}) {
		t.Fatal(p)
	}
}

// TestPER0063Recovery 旧待办有一位仍能办就不替换，无人先查，查到人只重派。
func TestPER0063Recovery(t *testing.T) {
	q, v := deskFixture("PENDING")
	v.Allowed = []string{"APPROVE", "REASSIGN", "EXCEPTION_RETURN", "LOOKUP"}
	for _, c := range []struct {
		pool   DeskPool // 原待办及按原规则重查结果
		label  string   // 核实后进度
		action string   // 唯一可见处置
	}{
		{DeskPool{Live: 1, Checked: true, New: 2}, "审批中", "APPROVE"},
		{DeskPool{}, "审批卡住", "LOOKUP"},
		{DeskPool{Checked: true, New: 1}, "审批卡住", "REASSIGN"},
		{DeskPool{Checked: true}, "审批卡住", "EXCEPTION_RETURN"},
	} {
		q.Pool = c.pool
		p, ok := q.Progress(v)
		if !ok || p.Label != c.label || !slices.Equal(p.Actions, []string{c.action}) {
			t.Fatal(c, p)
		}
	}
}

// TestPER0063Scope 组织任务、过期授权、越企业查询和未识别阶段一律不列。
func TestPER0063Scope(t *testing.T) {
	q, v := deskFixture("VERIFY")
	for _, change := range []func(*DeskCase, *DeskAccess){
		func(d *DeskCase, _ *DeskAccess) { d.Business = "ORG" },
		func(d *DeskCase, _ *DeskAccess) { d.Kind = "ORG" },
		func(d *DeskCase, _ *DeskAccess) { d.Stage = "REMOVED" },
		func(_ *DeskCase, a *DeskAccess) { a.Tenant++ },
		func(_ *DeskCase, a *DeskAccess) { a.Current = false },
	} {
		// 每次仅改变一项访问前提。
		d, a := q, v
		change(&d, &a)
		if _, ok := d.Progress(a); ok {
			t.Fatal("混入未获权任务")
		}
	}
}

// TestPER0063Arrival 实际报到、实到日被锁、尚未到岗与普通退回各自可查。
func TestPER0063Arrival(t *testing.T) {
	q, v := deskFixture("ARRIVAL")
	v.Allowed = []string{"NO_SHOW", "ARRIVED", "CHANGE_PLAN", "VERIFY_DATE", "TERMINATE", "APPROVE"}
	p, _ := q.Progress(v)
	if !slices.Contains(p.Actions, "NO_SHOW") || slices.Contains(p.Actions, "APPROVE") {
		t.Fatal(p)
	}
	q.Reported = true
	p, _ = q.Progress(v)
	if slices.Contains(p.Actions, "NO_SHOW") || slices.Contains(p.Actions, "CHANGE_PLAN") {
		t.Fatal(p)
	}
	// 已经报到只能查实受阻情况，不能确认未入职。
	q.Stage = "ARRIVAL_LOCKED"
	p, _ = q.Progress(v)
	if p.Tab != "待到岗" || p.Label != "已报到，实际日期受阻" || !slices.Equal(p.Actions, []string{"VERIFY_DATE", "TERMINATE"}) {
		t.Fatal(p)
	}
}

// TestPER0063Unknown 改期和正式结果分开查，未知时不先报失败，也不允许重发。
func TestPER0063Unknown(t *testing.T) {
	for _, kind := range []string{"ENTRY", "MOVE", "EXIT"} {
		q, v := deskFixture("FAILED")
		q.Kind, q.Unknown = kind, true
		v.Allowed = []string{"QUERY_DATE", "QUERY", "TERMINATE", "CONTINUE", "RETRY", "PHOTO", "NO_SHOW"}
		p, ok := q.Progress(v)
		if !ok || p.Label != "正在核对结果" || p.Waiting != "等系统核对" || !slices.Equal(p.Actions, []string{"QUERY"}) {
			t.Fatal(kind, p)
		}
	}
	// 改期结果未明只可回查原改期。
	q, v := deskFixture("DATE_FAILED")
	q.Unknown = true
	v.Allowed = []string{"QUERY_DATE", "QUERY", "TERMINATE", "CONTINUE"}
	p, ok := q.Progress(v)
	if !ok || p.Tab != "审批中" || p.Label == "没办成" || !slices.Equal(p.Actions, []string{"QUERY_DATE"}) {
		t.Fatal(p)
	}
}

// TestPER0063Name 同名须先由另一人核实，普通办理人没有处置按钮，审批中禁用接手。
func TestPER0063Name(t *testing.T) {
	q, v := deskFixture("VERIFY")
	q.NameReview = true
	v.Allowed = []string{"REVIEW_NAME", "SUBMIT", "TAKE_OVER", "CANCEL"}
	p, _ := q.Progress(v)
	if p.Waiting != "另一位 HR" || slices.Contains(p.Actions, "SUBMIT") || slices.Contains(p.Actions, "TAKE_OVER") {
		t.Fatal(p)
	}
	// 接手限于允许的环节。
	q.Transfer = true
	p, _ = q.Progress(v)
	if !slices.Contains(p.Actions, "TAKE_OVER") || p.Next != "转有权限的 HR" {
		t.Fatal(p)
	}
	q.Stage, q.Pool.Live = "PENDING", 1
	p, _ = q.Progress(v)
	if len(p.Actions) != 0 {
		t.Fatal("无权审批或接手", p)
	}
}

// TestPER0063Dispute 员工报告代录有误，批准和按已到岗改期均不可见。
func TestPER0063Dispute(t *testing.T) {
	q, v := deskFixture("PENDING")
	q.ByHR, q.Response, q.Pool.Live = true, "DISPUTED", 1
	v.Allowed = []string{"APPROVE", "RETURN", "ARRIVED", "ACTUAL_DATE", "MISMATCH"}
	p, _ := q.Progress(v)
	if !slices.Equal(p.Actions, []string{"RETURN"}) {
		t.Fatal(p)
	}
	q.Stage = "ARRIVAL"
	p, _ = q.Progress(v)
	if !slices.Equal(p.Actions, []string{"MISMATCH"}) {
		t.Fatal(p)
	}
}

// TestPER0063Plan 仅计划改期不提供实际查验，改期退回、撤回或终止回原待到岗。
func TestPER0063Plan(t *testing.T) {
	q, v := deskFixture("ARRIVAL_PLAN")
	v.Allowed = []string{"ARRIVED", "ACTUAL_DATE", "CHANGE_PLAN", "NO_SHOW"}
	p, ok := q.Progress(v)
	if !ok || p.Waiting != "现经办 HR 或到岗确认人" || !slices.Equal(p.Actions, []string{"CHANGE_PLAN"}) {
		t.Fatal(p)
	}
	// 已结束的改期单不能继续批准或退回。
	for _, stage := range []string{"DATE_RETURNED", "DATE_WITHDRAWN", "DATE_STOPPED"} {
		q.Stage = stage
		p, ok = q.Progress(v)
		if !ok || p.Tab != "待到岗" || p.Waiting != "到岗确认人" {
			t.Fatal(p)
		}
	}
}

// TestPER0063LastKnown 未知结果不能借页签泄露未经正式回执确认的终态。
func TestPER0063LastKnown(t *testing.T) {
	for _, kind := range []string{"MOVE", "EXIT", "ENTRY"} {
		q, v := deskFixture("APPLIED")
		q.Kind, q.Unknown = kind, true
		v.Allowed = []string{"QUERY", "APPROVE", "VIEW"}
		p, ok := q.Progress(v)
		if !ok || !slices.Contains([]string{"待到岗", "待生效", "待离职"}, p.Tab) || !slices.Equal(p.Actions, []string{"QUERY"}) {
			t.Fatal(p)
		}
	}
}

// TestPER0063Proxy 未获本人直接资格时只显示真实委托，代员工本人也不得审批。
func TestPER0063Proxy(t *testing.T) {
	q, v := deskFixture("PENDING")
	q.Pool.Live = 1
	v.Allowed = []string{"APPROVE", "WITHDRAW"}
	v.Principal = q.Subject
	if _, ok := q.Progress(v); ok {
		t.Fatal("代理自批")
	}
	v.Principal = "原审批人"
	p, ok := q.Progress(v)
	if !ok || p.ActingFor != v.Principal || p.Waiting != "审批人" || !slices.Contains(p.Actions, "APPROVE") {
		t.Fatal(p)
	}
}

// TestPER0063ReturnedReviews 审批退回保留进度，经办有当前送审资格且同名已核完才列送审。
func TestPER0063ReturnedReviews(t *testing.T) {
	q, v := deskFixture("RETURNED")
	v.Allowed = []string{"SUBMIT", "VERIFY"}
	p, ok := q.Progress(v)
	if !ok || p.Label != "审批退回" || !slices.Contains(p.Actions, "SUBMIT") || !slices.Contains(p.Actions, "VERIFY") {
		t.Fatal("已核验的退回稿缺少核验或重新送审入口")
	}
	// 查重未完成或当前没有送审权限都不能操作。
	q.NameReview = true
	if p, _ := q.Progress(v); slices.Contains(p.Actions, "SUBMIT") {
		t.Fatal("同名待核仍可送审")
	}
	q.NameReview = false
	v.Allowed = []string{"VERIFY"}
	if p, _ := q.Progress(v); slices.Contains(p.Actions, "SUBMIT") {
		t.Fatal("无权送审")
	}
}
