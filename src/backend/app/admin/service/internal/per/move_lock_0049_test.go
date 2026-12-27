// 锁期按公司、账套、业务、核准时刻以及实际改写的每一日求交集。
package per

import (
	"testing"
	"time"

	"go-wind-admin/app/admin/service/internal/orgfacts"
)

// lockFacts 只锁接收方最后一天，启用时刻和业务日零点相同。
func lockFacts() MoveFacts {
	f := moveFacts()
	f.Locks = []MoveLock{{Tenant: 1, Book: 2, Company: "Y", Kind: "TRANSFER", ID: 60, Version: 2, State: "ACTIVE", First: "2026-12-27",
		Last: "2026-12-29", EffectiveAt: f.At, Maker: "config", Checker: "review"}}
	return f
}

// TestPER0049LockFirst 确认或核查先正式登记受阻才废旧取消，双人取消本身不触发锁期核查。
func TestPER0049LockFirst(t *testing.T) {
	m, cancel := cancelRequest(t, pendingMove())
	f := lockFacts()
	for _, a := range []MoveAction{moveAction(m, "past", "CONFIRM"), moveAction(m, "judge", "INSPECT")} {
		d, err := m.Decide(f, a)
		if err != nil || d.Action != "BLOCK" || d.State != "BLOCKED" || d.Invalidate != 17 || d.ReleaseRevision != 0 {
			t.Fatal("先锁仍取消或执行", d.Action, err)
		}
		// 只记录实际相交日及核准版本。
		if d.Block.Issue != "PER_PERIOD_LOCK" || len(d.Block.Hits) != 1 || d.Block.Hits[0].Version != 2 {
			t.Fatal("缺核准引用")
		}
		if d.Block.Hits[0].Period != (orgfacts.Period{From: "2026-12-27", Until: "2026-12-28"}) {
			t.Fatal("交集不实")
		}
	}
	// 取消先办成则只退原修订，不写成受阻。
	d, err := m.Decide(f, cancel)
	if err != nil || d.Action != "CANCEL" || d.State != "TERMINATED" || d.ReleaseRevision != m.Current.Revision || d.Block.Issue != "" {
		t.Fatal("待生效取消被当成主动查锁", d.Action, err)
	}
	testEarlyInspect(t, m, f)
}

// testEarlyInspect 提前核实冲突不必等到执行日。
func testEarlyInspect(t *testing.T, m MoveCase, f MoveFacts) {
	t.Helper()
	m.Due = "2026-12-27"
	d, err := m.Decide(f, moveAction(m, "judge", "INSPECT"))
	if err != nil || d.Action != "BLOCK" {
		t.Fatal("未到日漏拦", err)
	}
}

// TestPER0049LockScope 未到启用时刻、无交集、停用或范围外的锁不影响合法生效。
func TestPER0049LockScope(t *testing.T) {
	m := pendingMove()
	for _, change := range []func(*MoveLock){
		func(l *MoveLock) { l.Tenant++ }, func(l *MoveLock) { l.Company = "J" }, func(l *MoveLock) { l.Book = 1 },
		func(l *MoveLock) { l.Kind = "PAY" }, func(l *MoveLock) { l.First = "2026-12-28" },
		func(l *MoveLock) { l.First, l.Last = "2026-12-23", "2026-12-24" }, func(l *MoveLock) { l.State = "DISABLED" },
		func(l *MoveLock) { l.EffectiveAt = l.EffectiveAt.Add(time.Nanosecond) },
	} {
		f := lockFacts()
		// 只变化一个适用条件。
		change(&f.Locks[0])
		d, err := m.Decide(f, moveAction(m, "hr", "CONFIRM"))
		if err != nil || d.Action != "CONFIRM" {
			t.Fatal("扩大锁期", d.Action, err)
		}
	}
}

// TestPER0049Uncertain 缺双人核准、仍在核实或更正中的记录都不得用来终止。
func TestPER0049Uncertain(t *testing.T) {
	m, _ := cancelRequest(t, pendingMove())
	for _, change := range []func(*MoveLock){
		func(l *MoveLock) { l.Checker = l.Maker }, func(l *MoveLock) { l.State = "PENDING" },
		func(l *MoveLock) { l.State = "CORRECTING" }, func(l *MoveLock) { l.Version = 0 },
	} {
		f := lockFacts()
		change(&f.Locks[0])
		d, err := m.Decide(f, moveAction(m, "hr", "INSPECT"))
		if err != nil || d.Action != "VERIFY" || d.ReleaseRevision != 0 || d.Invalidate != 0 {
			t.Fatal("待核当作锁死", d.Action, err)
		}
	}
}

// singleMove 统一按单公司复查所有异动类型。
func singleMove(kind string) MoveCase {
	m := pendingMove()
	m.Changes = m.Changes[:1]
	m.Kind, m.Target = kind, ""
	if kind == "END_SUPPORT" || kind == "END_PART" {
		m.NaturalLast = "2026-12-27"
	}
	return m
}

// TestPER0049Kinds 锁定首日、末日、选定日与实际改写日都核对。
func TestPER0049Kinds(t *testing.T) {
	for _, kind := range []string{"PROBATION", "MOVE", "PAY", "TYPE", "PROMOTE", "ADD_PART", "END_PART", "SUPPORT", "END_SUPPORT"} {
		m := singleMove(kind)
		f := lockFacts()
		l := &f.Locks[0]
		l.Book, l.Company, l.Kind = 1, "J", kind
		l.First, l.Last = "2026-12-24", m.Due
		// 退旧差额即使从次日才发生，仍核本次选定末日。
		m.Changes[0].Period.From = "2026-12-26"
		d, err := m.Decide(f, moveAction(m, "hr", "CONFIRM"))
		if err != nil || d.Action != "BLOCK" || len(d.Block.Hits) != 1 || d.Block.Hits[0].Period.From != m.Due {
			t.Fatal("漏锁选定日", kind, err)
		}
	}
}

// TestPER0049Natural 迟办保留原日，跨过兼岗或支援自然末日才转受阻。
func TestPER0049Natural(t *testing.T) {
	for _, kind := range []string{"END_PART", "END_SUPPORT"} {
		m, a := cancelRequest(t, singleMove(kind))
		f := moveFacts()
		f.At = f.At.AddDate(0, 0, 3).Add(-time.Nanosecond)
		d, err := m.Decide(f, moveAction(m, "past", "CONFIRM"))
		if err != nil || d.Action != "CONFIRM" {
			t.Fatal("末日仍可按原选择执行", kind, err)
		}
		// 自然到期不退原有实占。
		f.At = f.At.Add(time.Nanosecond)
		d, err = m.Decide(f, a)
		if err != nil || d.Action != "BLOCK" || d.Block.NaturalLast != m.NaturalLast || d.Invalidate != 17 || d.ReleaseRevision != 0 {
			t.Fatal("漏记自然到期", kind, err)
		}
	}
}

// TestPER0049ProposeLock 锁启用本身不使提出取消成为正式核查，提议后主动核查才使该提议失效。
func TestPER0049ProposeLock(t *testing.T) {
	m, f := pendingMove(), lockFacts()
	a := moveAction(m, "one", "PROPOSE")
	first, err := m.Decide(f, a)
	if err != nil || first.Action != "PROPOSE" || first.State != "READY" || first.Pending == nil || first.ReleaseRevision != 0 {
		t.Fatal("锁启用时未能提出取消", first.Action, err)
	}
	m.Pending = first.Pending
	check, err := m.Decide(f, moveAction(m, "judge", "INSPECT"))
	if err != nil || check.State != "BLOCKED" || check.Invalidate != a.Decision || check.Block.Issue != "PER_PERIOD_LOCK" {
		t.Fatal("正式登记受阻未作废原提议", check.Action, err)
	}
}
