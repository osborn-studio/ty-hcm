// 原绑定、服务授权与执行条件必须来自派发时的复核。
package per

import (
	"go-wind-admin/app/admin/service/internal/flow"
	"strings"
	"testing"
	"time"
)

// gateSample 申请人不同于受理处置人。
func gateSample() (flow.Execution, flow.Command, EntryGate) {
	a := flow.Actor{MemberID: 21, BindingID: 33, PersonKey: "origin"}
	basis := flow.Effect{TenantID: 3, BookID: 2, InstructionKey: "test", HandlerCode: "PER_ENTRY", EffectKey: "effect", InputDigest: strings.Repeat("a", 64)}
	e := flow.Execution{Identity: basis, State: "READY", Version: 1, DueAt: time.Now(), InitiatorKey: a.PersonKey}
	c := flow.Command{Action: "DISPATCH", ExpectedVersion: 1, At: e.DueAt, Authorized: true, Eligible: true, InitiatorKey: a.PersonKey}
	return e, c, EntryGate{Original: a, Current: a, Active: true, Granted: true, Service: true, Frozen: true, Dependencies: true}
}

// TestPERExecutionGateDue 到期边界按绝对时间核对。
func TestPERExecutionGateDue(t *testing.T) {
	e, c, g := gateSample()
	c.At = e.DueAt.Add(-1)
	if got, err := GateEntry(e, c, g); err == nil || got != e {
		t.Fatal("提前执行")
	}
	c.At = e.DueAt
	got, err := GateEntry(e, c, g)
	if err != nil || got.State != "CHECKING" || got.AttemptNo != 1 {
		t.Fatal("到期未登记", err)
	}
}

// TestPERExecutionGateBound 即便调用人误传有效也不能继承身份。
func TestPERExecutionGateBound(t *testing.T) {
	e, c, original := gateSample()
	cases := []func(*EntryGate){
		func(g *EntryGate) { g.Current.BindingID++ }, func(g *EntryGate) { g.Current.MemberID++ },
		func(g *EntryGate) { g.Current.PersonKey = "new" }, func(g *EntryGate) { g.Active = false },
		func(g *EntryGate) { g.Granted = false }, func(g *EntryGate) { g.Service = false },
		func(g *EntryGate) { g.Frozen = false }, func(g *EntryGate) { g.Dependencies = false }, func(g *EntryGate) { g.Permanent = true },
	}
	// 失效仅生成受阻，不能投递。
	for n, change := range cases {
		g := original
		change(&g)
		blocked, err := GateEntry(e, c, g)
		if err != nil || blocked.State != "BLOCKED" || blocked.AttemptNo != 0 {
			t.Fatal("未阻断", n, err)
		}
	}
}

// TestPERExecutionGateRestore 恢复与终止均另核资格和旧版本。
func TestPERExecutionGateRestore(t *testing.T) {
	e, c, g := gateSample()
	e.State = "BLOCKED"
	c.Action, c.CommandID, c.Reason, c.EvidenceRef, c.Permanent = "TERMINATE", 45, "来源已核销", "proof", true
	if _, err := GateEntry(e, c, g); err == nil {
		t.Fatal("临时失权不能终止")
	}
	g.Permanent = true
	done, err := GateEntry(e, c, g)
	if err != nil || done.State != "TERMINATED" {
		t.Fatal("无投递时未终止", err)
	}
	// 终止后不得恢复，临时中断复核通过则允许。
	verifyGateRestore(t, e, c, done)
}

// verifyGateRestore 只接受重新核实的原始资格。
func verifyGateRestore(t *testing.T, e flow.Execution, c flow.Command, done flow.Execution) {
	t.Helper()
	_, _, g := gateSample()
	g.Permanent = true
	var err error
	c.Action = "RESTORE"
	if _, err = GateEntry(e, c, g); err == nil {
		t.Fatal("永久失效错误恢复")
	}
	// 重新符合条件时仍须核对指令旧版。
	g.Permanent = false
	if _, err = GateEntry(done, c, g); err == nil {
		t.Fatal("旧恢复覆盖终止")
	}
	if next, err := GateEntry(e, c, g); err != nil || next.State != "READY" {
		t.Fatal("未恢复", err)
	}
}
