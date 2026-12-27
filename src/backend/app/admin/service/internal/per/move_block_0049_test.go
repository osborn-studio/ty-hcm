// 处置必须对本次已入账的受阻证据签署，不能把旧决定移到重锁后的同一天。
package per

import (
	"reflect"
	"testing"
	"time"
)

// blockedMove 模拟上一命令已提交受阻事件、关闭取消和升执行版本。
func blockedMove(t *testing.T, m MoveCase, f MoveFacts, block int64) MoveCase {
	t.Helper()
	d, err := m.Decide(f, moveAction(m, "hr", "INSPECT"))
	if err != nil || d.Action != "BLOCK" || d.State != "BLOCKED" || d.ReleaseRevision != 0 {
		t.Fatal("缺少受阻前态", d.Action, err)
	}
	m.Current.BlockID, m.Current.State = block, d.State
	m.Current.Version++
	m.Block, m.Pending = d.Block, nil
	return m
}

// termination 独立人按本单、本代和本次阻碍签名。
func termination(m MoveCase) MoveAction {
	a := moveAction(m, "judge", "TERMINATE")
	a.Signed = a.Actor.Basis
	a.Evidence = "proof"
	return a
}

// TestPER0049Terminate 确有独立锁定事由时不因经办临时失权滞留；终点不得再退。
func TestPER0049Terminate(t *testing.T) {
	f := lockFacts()
	f.Eligible = false
	m := blockedMove(t, pendingMove(), f, 3)
	refuseMove(t, m, f, moveAction(m, "hr", "CANCEL"))
	d, err := m.Decide(f, termination(m))
	if err != nil || d.Action != "TERMINATE" || d.State != "TERMINATED" || d.ReleaseRevision != 8 {
		t.Fatal("有有效锁定仍不能终止", d.Action, err)
	}
	// 同一终点只有首次写入能解除在办。
	m.Current.State = d.State
	d, err = m.Decide(f, termination(m))
	if err != nil || d.Action != "READ" || d.ReleaseRevision != 0 {
		t.Fatal("重复退额", err)
	}
}

// TestPER0049Independent 关单前失权、换绑、缺证或碰到回避名单均使已签处置失效。
func TestPER0049Independent(t *testing.T) {
	f := lockFacts()
	m := blockedMove(t, pendingMove(), f, 3)
	for _, edit := range []func(*MoveAction){
		func(a *MoveAction) { a.Actor.Root = "worker" }, func(a *MoveAction) { a.Actor.Root = "past" },
		func(a *MoveAction) { a.Actor.Principal = "applicant" }, func(a *MoveAction) { a.Actor.Basis = "new" },
		func(a *MoveAction) { a.Actor.Action = "CONFIG" }, func(a *MoveAction) { a.Actor.Areas = a.Actor.Areas[:1] },
		func(a *MoveAction) { a.Evidence = "" }, func(a *MoveAction) { a.Reason = " " },
	} {
		// 身份和证据均要重读。
		a := termination(m)
		edit(&a)
		d, err := m.Decide(f, a)
		if err != nil || d.Action != "VOID_TERMINATION" || d.VoidTermination != a.Decision || d.ReleaseRevision != 0 {
			t.Fatal("失效签名继续有效", d.Action, err)
		}
	}
}

// TestPER0049Relock 先恢复原资格和原日，重新受阻后不得沿用原签名，即使原因文字相同。
func TestPER0049Relock(t *testing.T) {
	m := blockedMove(t, pendingMove(), lockFacts(), 3)
	old := termination(m)
	r, err := m.Decide(moveFacts(), old)
	if err != nil || r.State != "READY" || r.Action != "RESTORE" || r.VoidTermination != old.Decision || r.ReleaseRevision != 0 {
		t.Fatal("解锁误关单", r.Action, err)
	}
	// 恢复不是确认。后来重锁必须重新记受阻。
	m.Current.State, m.Current.BlockID, m.Block = r.State, 0, MoveBlock{}
	m.Current.Version++
	m = blockedMove(t, m, lockFacts(), 5)
	refuseMove(t, m, lockFacts(), old)
	old.Expected.Version = m.Current.Version
	refuseMove(t, m, lockFacts(), old)
	if d, err := m.Decide(lockFacts(), termination(m)); err != nil || d.Action != "TERMINATE" {
		t.Fatal("误挡新签名", err)
	}
}

// TestPER0049Recheck 依据改变重记阻碍，更正未明只核实，已解锁但原资格未恢复不能自动执行。
func TestPER0049Recheck(t *testing.T) {
	m := blockedMove(t, pendingMove(), lockFacts(), 3)
	for _, v := range []struct {
		edit func(*MoveFacts) // 只改变一个锁内依据
		want string           // 本次允许的处理
	}{
		{func(f *MoveFacts) { f.Locks[0].Version++ }, "BLOCK"},
		{func(f *MoveFacts) { f.Locks[0].State = "CORRECTING" }, "VERIFY"},
		{func(f *MoveFacts) { f.Locks = nil; f.Eligible = false }, "WAIT"},
	} {
		f := lockFacts()
		v.edit(&f)
		d, err := m.Decide(f, termination(m))
		if err != nil || d.Action != v.want || d.VoidTermination != 17 || d.State != "BLOCKED" || d.ReleaseRevision != 0 {
			t.Fatal("旧阻碍复活", v.want, d.Action, err)
		}
	}
}

// TestPER0049Expired 自然到期后终止仅关提前结束申请，不退原已实现占用。
func TestPER0049Expired(t *testing.T) {
	f := moveFacts()
	f.At = f.At.Add(72 * time.Hour)
	for _, kind := range []string{"END_PART", "END_SUPPORT"} {
		m := blockedMove(t, singleMove(kind), f, 9)
		d, err := m.Decide(f, termination(m))
		if err != nil || d.Action != "TERMINATE" || d.ReleaseRevision != m.Current.Revision {
			t.Fatal("未关闭原提前结束", d.Action, err)
		}
		// 未查清不允许释放。
		waiting := f
		waiting.Sealed = false
		d, err = m.Decide(waiting, termination(m))
		if err != nil || d.Action != "QUERY" || d.ReleaseRevision != 0 {
			t.Fatal("旧尝试仍可能成功")
		}
	}
}

// TestPER0049Feedback 即便回查成功早于本地回执落账，也不得按原未执行状态再关。
func TestPER0049Feedback(t *testing.T) {
	m, a := cancelRequest(t, pendingMove())
	f := lockFacts()
	f.Result = "APPLIED"
	d, err := m.Decide(f, a)
	if err != nil || d.Action != "READ" || d.State != "APPLIED" || d.ReleaseRevision != 0 {
		t.Fatal("查实成功未回读生效终态", d, err)
	}
	// 只有锁期和原段自然到期由本规则处置。
	m = blockedMove(t, pendingMove(), lockFacts(), 3)
	m.Block = MoveBlock{Issue: "PER_DEPENDENCY"}
	refuseMove(t, m, moveFacts(), termination(m))
}

// TestPER0049CancelWon 双人取消先成功，仍持待生效快照的确认请求只能回读。
func TestPER0049CancelWon(t *testing.T) {
	m, cancel := cancelRequest(t, pendingMove())
	checkConcurrentClose(t, m, moveFacts(), cancel)
}

// TestPER0049TerminationWon 独立终止先成功，本地尚为受阻时也不能再次释放。
func TestPER0049TerminationWon(t *testing.T) {
	f := lockFacts()
	m := blockedMove(t, pendingMove(), f, 3)
	checkConcurrentClose(t, m, f, termination(m))
}

// checkConcurrentClose 用另一请求实际办成的结果回查，故意保留旧请求的本地前态。
func checkConcurrentClose(t *testing.T, m MoveCase, f MoveFacts, first MoveAction) {
	t.Helper()
	closed, err := m.Decide(f, first)
	if err != nil || closed.Action != first.Action || closed.State != "TERMINATED" || closed.ReleaseRevision != m.Current.Revision {
		t.Fatal("先办请求未关闭原修订", closed, err)
	}
	// 回读只给终态，不夹带退额、作废或其他写入信号。
	f.Result = closed.State
	got, err := m.Decide(f, moveAction(m, "past", "CONFIRM"))
	if err != nil || !reflect.DeepEqual(got, MoveDecision{Action: "READ", State: "TERMINATED"}) {
		t.Fatal("未回读并发关闭终态", got, err)
	}
}

// TestPER0049UnverifiedTermination 未核实的关闭结果不能改变当前状态，仍须查原指令。
func TestPER0049UnverifiedTermination(t *testing.T) {
	m, cancel := cancelRequest(t, pendingMove())
	f := moveFacts()
	f.Result, f.Verified = "TERMINATED", false
	got, err := m.Decide(f, cancel)
	if err != nil || !reflect.DeepEqual(got, MoveDecision{Action: "QUERY", State: "READY"}) {
		t.Fatal("误认未核实的终态", got, err)
	}
}

// TestPER0049SecondLost 有效第二人签署后至提交前失权，作废原请求，未绑定的冒名操作不得作废合法请求。
func TestPER0049SecondLost(t *testing.T) {
	m, a := cancelRequest(t, pendingMove())
	a.Signed = a.Actor.Basis
	a.Actor.Basis = ""
	d, err := m.Decide(moveFacts(), a)
	if err != nil || d.Action != "VOID_CANCEL" || d.Invalidate != 17 || d.ReleaseRevision != 0 {
		t.Fatal("已签第二人失权未退请求", err)
	}
	a.Signed = ""
	refuseMove(t, m, moveFacts(), a)
}

// TestPER0049ScopeAndDay 从两边在办验证解除。换组异动和工资金额异动均核锁期。
func TestPER0049ScopeAndDay(t *testing.T) {
	m, a := cancelRequest(t, pendingMove())
	move := Matter{ID: 8, Tenant: 1, Subject: m.Person, Company: "J", Target: "Y", Kind: "TRANSFER", Stage: "APPROVED", Period: m.Changes[0].Period}
	d, err := m.Decide(moveFacts(), a)
	if err != nil || d.ReleaseRevision != 8 {
		t.Fatal(err)
	}
	for _, company := range []string{"J", "Y"} {
		exit := Matter{ID: 9, Tenant: 1, Subject: m.Person, Company: company, Kind: "EXIT", Stage: "PENDING", Period: move.Period}
		move.Stage = "APPROVED"
		if _, err = CheckMatters(exit, []Matter{move}); err == nil {
			t.Fatal("未关先让路")
		}
		// 只有关闭后才可办理双方离职。
		move.Stage = "CLOSED"
		if _, err = CheckMatters(exit, []Matter{move}); err != nil {
			t.Fatal("关后仍拦", err)
		}
	}
}

// TestPER0049PayGroup 单独换组也要核生效日范围。
func TestPER0049PayGroup(t *testing.T) {
	m, f := singleMove("PAY_GROUP"), lockFacts()
	f.Locks[0].Kind, f.Locks[0].Company, f.Locks[0].Book = m.Kind, "J", 1
	d, err := m.Decide(f, moveAction(m, "hr", "CONFIRM"))
	if err != nil || d.Action != "BLOCK" {
		t.Fatal("换组漏核", err)
	}
}
