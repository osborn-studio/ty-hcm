// 原经办事由不得绕过冻结内容、实际到岗依据和处理方资格。
package per

import (
	"testing"

	"go-wind-admin/app/admin/service/internal/flow"
)

// TestPER0016OwnerGate 即使底层收到误用的豁免事由，非入职和原身份不完整的指令仍不能投递。
func TestPER0016OwnerGate(t *testing.T) {
	e, c, g := gateSample()
	g.Active, g.Granted, g.Current = false, false, flow.Actor{}
	for _, cause := range []string{"DISABLED", "LEFT", "REBOUND", "SCOPE_LOST", "UNKNOWN", ""} {
		g.OwnerCause = cause
		n, err := GateEntry(e, c, g)
		allow := cause == "DISABLED" || cause == "LEFT"
		if err != nil || (n.State == "CHECKING") != allow {
			t.Fatalf("原经办事由 %s 核对错误", cause)
		}
		// 只改变指令办理类别，其他条件完全相同。
		term := e
		term.Identity.HandlerCode = "PER_TERM"
		if n, err = GateEntry(term, c, g); err != nil || n.State != "BLOCKED" || n.AttemptNo != 0 {
			t.Fatal("异动错误沿用入职豁免")
		}
	}
}

// TestPER0016OwnerChecks 原经办离职时逐项缺失必要事实，均须拦截在投递之前。
func TestPER0016OwnerChecks(t *testing.T) {
	e, c, g := gateSample()
	g.Active, g.Granted, g.Current, g.OwnerCause = false, false, flow.Actor{}, "LEFT"
	checks := []func(*EntryGate){
		func(x *EntryGate) { x.Original.BindingID = 0 }, func(x *EntryGate) { x.Original.MemberID = 0 },
		func(x *EntryGate) { x.Original.PersonKey = "other" }, func(x *EntryGate) { x.Frozen = false },
		func(x *EntryGate) { x.Service = false }, func(x *EntryGate) { x.Dependencies = false },
		func(x *EntryGate) { x.Permanent = true },
	}
	// 每轮从完整资格重新开始，仅移除一项，避免前一轮的拒绝掩盖问题。
	for i, alter := range checks {
		v := g
		alter(&v)
		if n, err := GateEntry(e, c, v); err != nil || n.State != "BLOCKED" || n.AttemptNo != 0 {
			t.Fatal("错误豁免其他必要事实", i, err)
		}
	}
}
