// 未办成的双人取消只是待核，不改变批准版本和在办占用。
package per

import (
	"testing"
	"time"

	"go-wind-admin/app/admin/service/internal/orgfacts"
)

// pendingMove 甲调乙，两边分别需要完整权限。
func pendingMove() MoveCase {
	p := orgfacts.Period{From: "2026-12-25", Until: "2026-12-28"}
	a := MoveWindow{Area: ActionArea{Book: 1, Company: "J", Store: "A"}, Period: p}
	b := MoveWindow{Area: ActionArea{Book: 2, Company: "Y", Store: "B"}, Period: p}
	k := MoveVersion{Tenant: 1, Revision: 8, Execution: 4, Version: 2, Generation: 1, State: "READY", Approval: "approved"}
	return MoveCase{Current: k, Kind: "TRANSFER", Person: "worker", Company: "J", Target: "Y", Due: p.From,
		Changes: []MoveWindow{a, b}, Excluded: []string{"past", "applicant"}}
}

// moveFacts 核准当地日与执行状态由锁内重读取得。
func moveFacts() MoveFacts {
	return MoveFacts{At: time.Date(2026, 12, 24, 16, 0, 0, 0, time.UTC).In(time.Local), Zone: "Asia/Shanghai",
		Result: "NOT_APPLIED", Sealed: true, Eligible: true, Verified: true}
}

// moveAction 核对授权对应本次原单、范围、绑定及动作。
func moveAction(m MoveCase, root, action string) MoveAction {
	a := ActionAuthority{Tenant: 1, Root: root, Basis: "grant-" + root, Action: action}
	for _, v := range m.Changes {
		a.Areas = append(a.Areas, v.Area)
	}
	return MoveAction{Action: action, Actor: a, Expected: m.Current, Reason: "reason", Decision: 17}
}

// cancelRequest 仅取得待核凭据，不能改变批准和退额。
func cancelRequest(t *testing.T, m MoveCase) (MoveCase, MoveAction) {
	t.Helper()
	f := moveFacts()
	f.At = f.At.Add(-time.Hour)
	a := moveAction(m, "one", "PROPOSE")
	first, err := m.Decide(f, a)
	if err != nil || first.Action != "PROPOSE" || first.Pending == nil || first.ReleaseRevision != 0 {
		t.Fatal("提前关单", err)
	}
	m.Pending = first.Pending
	confirm := moveAction(m, "two", "CANCEL")
	confirm.Proposer = a.Actor
	return m, confirm
}

// TestPER0049Cancel 正常提前取消须两人，只有第二人确认时才解除原修订在办。
func TestPER0049Cancel(t *testing.T) {
	m, a := cancelRequest(t, pendingMove())
	f := moveFacts()
	f.At = f.At.Add(-time.Hour)
	d, err := m.Decide(f, a)
	if err != nil || d.Action != "CANCEL" || d.State != "TERMINATED" || d.ReleaseRevision != 8 || d.Pending != nil {
		t.Fatal("未双人取消", d.Action, err)
	}
	// 取消先结束不再执行、不重复退额。
	m.Current.State, m.Pending = d.State, nil
	for _, action := range []string{"CONFIRM", "CANCEL", "TERMINATE"} {
		d, err = m.Decide(moveFacts(), moveAction(m, "two", action))
		if err != nil || d.Action != "READ" || d.ReleaseRevision != 0 {
			t.Fatal("重复关闭或执行", d, err)
		}
	}
}

// TestPER0049Propose 失权、本人、空原因、重复请求或冒用旧版本不能新提或借机终止。
func TestPER0049Propose(t *testing.T) {
	m := pendingMove()
	for _, edit := range []func(*MoveAction){
		func(a *MoveAction) { a.Reason = " " }, func(a *MoveAction) { a.Actor.Root = "worker" },
		func(a *MoveAction) { a.Actor.Areas = a.Actor.Areas[:1] }, func(a *MoveAction) { a.Actor.Principal = "worker" },
		func(a *MoveAction) { a.Expected.Revision++ }, func(a *MoveAction) { a.Expected.Generation++ },
		func(a *MoveAction) { a.Actor.Action = "CANCEL" }, func(a *MoveAction) { a.Decision = 0 },
	} {
		a := moveAction(m, "one", "PROPOSE")
		edit(&a)
		refuseMove(t, m, moveFacts(), a)
	}
	// 已提出后不允许再提或单人跳过复核。
	m, _ = cancelRequest(t, m)
	refuseMove(t, m, moveFacts(), moveAction(m, "three", "PROPOSE"))
	refuseMove(t, m, moveFacts(), moveAction(m, "three", "TERMINATE"))
}

// refuseMove 无效命令不得使已经占用的数量回流。
func refuseMove(t *testing.T, m MoveCase, f MoveFacts, a MoveAction) {
	t.Helper()
	d, err := m.Decide(f, a)
	if err == nil || d.ReleaseRevision != 0 || d.State == "TERMINATED" {
		t.Fatal("错误接受", a.Action, d.Action)
	}
}

// TestPER0049Pair 两方同根、员工或代理绕过回避、越权和篡改原决议号均不能取消。
func TestPER0049Pair(t *testing.T) {
	for _, edit := range []func(*MoveAction){
		func(a *MoveAction) { a.Actor.Root = "one" }, func(a *MoveAction) { a.Actor.Root = "worker" },
		func(a *MoveAction) { a.Actor.Principal = "one" }, func(a *MoveAction) { a.Actor.Principal = "worker" },
		func(a *MoveAction) { a.Actor.Areas = a.Actor.Areas[:1] }, func(a *MoveAction) { a.Decision++ },
		func(a *MoveAction) { a.Expected.Execution++ }, func(a *MoveAction) { a.Actor.Action = "PROPOSE" },
	} {
		m, a := cancelRequest(t, pendingMove())
		edit(&a)
		refuseMove(t, m, moveFacts(), a)
	}
}

// TestPER0049Lost 第一人失权、改绑或原修订改变，旧取消明确失效，不能靠重新登录激活。
func TestPER0049Lost(t *testing.T) {
	for _, edit := range []func(*MoveCase, *MoveAction){
		func(m *MoveCase, a *MoveAction) { a.Proposer.Basis = "new" },
		func(m *MoveCase, a *MoveAction) { a.Proposer.Areas = a.Proposer.Areas[1:] },
		func(m *MoveCase, a *MoveAction) { a.Proposer.Principal = "two" },
		func(m *MoveCase, a *MoveAction) { m.Pending.Version.Generation++ },
	} {
		m, a := cancelRequest(t, pendingMove())
		// 每次只改变一个资格或版本。
		edit(&m, &a)
		d, err := m.Decide(moveFacts(), a)
		if err != nil || d.Action != "VOID_CANCEL" || d.Invalidate != 17 || d.ReleaseRevision != 0 || d.State != "READY" {
			t.Fatal("未作废原取消", err)
		}
	}
}

// TestPER0049Unknown 任意一方执行、取消或终止结果未核清时，只查原指令，不重投或释放。
func TestPER0049Unknown(t *testing.T) {
	m, _ := cancelRequest(t, pendingMove())
	for _, edit := range []func(*MoveFacts){
		func(f *MoveFacts) { f.Result = "UNKNOWN" }, func(f *MoveFacts) { f.Verified = false }, func(f *MoveFacts) { f.Sealed = false },
	} {
		f := moveFacts()
		edit(&f)
		// 未知结果优先于业务动作。
		for _, action := range []string{"CONFIRM", "CANCEL", "PROPOSE", "TERMINATE", "INSPECT"} {
			a := moveAction(m, "two", action)
			d, err := m.Decide(f, a)
			if err != nil || d.Action != "QUERY" || d.Invalidate != 0 || d.ReleaseRevision != 0 {
				t.Fatal("结果未明仍有副作用", action, d.Action, err)
			}
		}
	}
}

// TestPER0049ExecuteFirst 当地日到期前只等待。首人取消不妨碍确认，先取得执行权则作废未完成取消。
func TestPER0049ExecuteFirst(t *testing.T) {
	m, cancel := cancelRequest(t, pendingMove())
	f, a := moveFacts(), moveAction(m, "past", "CONFIRM")
	early := f
	early.At = early.At.Add(-time.Nanosecond)
	d, err := m.Decide(early, a)
	if err != nil || d.Action != "WAIT" || d.Invalidate != 0 || d.State != "READY" {
		t.Fatal("未到日不是受阻", d.Action, err)
	}
	d, err = m.Decide(f, a)
	if err != nil || d.Action != "CONFIRM" || d.State != "CHECKING" || d.Invalidate != 17 || d.ReleaseRevision != 0 {
		t.Fatal("先确认", d.Action, err)
	}
	// 成功后即使旧按钮带原始签名也不再取消。
	m.Current.State = "APPLIED"
	d, err = m.Decide(f, cancel)
	if err != nil || d.Action != "READ" || d.ReleaseRevision != 0 {
		t.Fatal("回退已生效", d.Action, err)
	}
}

// TestPER0049Waiting 未实际执行且仅等原资格或核号时，正常双人取消依然可用。
func TestPER0049Waiting(t *testing.T) {
	m, cancel := cancelRequest(t, pendingMove())
	f := moveFacts()
	f.Eligible = false
	d, err := m.Decide(f, moveAction(m, "past", "CONFIRM"))
	if err != nil || d.State != "READY" || d.Action != "WAIT" {
		t.Fatal("等待误成受阻", d.Action, err)
	}
	d, err = m.Decide(f, cancel)
	if err != nil || d.Action != "CANCEL" {
		t.Fatal("误挡正常取消", d.Action, err)
	}
}
