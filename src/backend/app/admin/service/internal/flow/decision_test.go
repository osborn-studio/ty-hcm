// 固定审批、冻结及并发决定的纯逻辑验收。
package flow

import (
	"sync/atomic"
	"testing"
)

// draft 提供可以暂存的草稿。
func draft() Revision {
	return Revision{Number: 1, Version: 1, Owner: distinct(1, "creator"), State: "DRAFT"}
}

// act 模拟仓储已核准的操作者及页面期望版本。
func act(r Revision, action string, actor Actor) Decision {
	return Decision{Action: action, Actor: actor, Authorized: true, ExpectedVersion: r.Version, Number: r.Number, Generation: r.Generation}
}

// submission 附上预览及确认前的实时依据。
func submission(r Revision) Decision {
	b := Basis{RuleID: 1, Steps: 1, Digest: "frozen", EffectiveAt: at}
	c := act(r, "SUBMIT", r.Owner)
	c.Complete, c.Preview, c.Current, c.Next = true, b, b, route(distinct(2, "reviewer"))
	return c
}

// transition 验证成功迁移的状态和版本。
func transition(t *testing.T, r Revision, c Decision, state string) Revision {
	t.Helper()
	out, err := Decide(r, c)
	requireError(t, err, nil)
	// 原行变化单调递增，新修订从一开始。
	if out.State != state || (out.Number == r.Number && out.Version != r.Version+1) {
		t.Fatalf("迁移状态或版本不正确: %v", out)
	}
	return out
}

// pending 送审一笔完整单据。
func pending(t *testing.T) Revision {
	t.Helper()
	return transition(t, draft(), submission(draft()), "PENDING")
}

// rejected 任何拒绝都不得污染原值。
func rejected(t *testing.T, r Revision, c Decision, want error) {
	t.Helper()
	got, err := Decide(r, c)
	requireError(t, err, want)
	// 错误路径不可推进业务状态。
	if got != r {
		t.Fatal("拒绝改变了单据")
	}
}

// C13、C14 缺件不发任务且可暂存，提交后旧编辑窗口失效。
func TestFlowSaveSubmit(t *testing.T) {
	r := draft()
	r = transition(t, r, act(r, "SAVE", r.Owner), "DRAFT")
	c := submission(r)
	c.Complete = false
	rejected(t, r, c, ErrIncomplete)
	// 冒用他人身份不得提交。
	c.Complete = true
	c.Actor = distinct(8, "other")
	rejected(t, r, c, ErrForbidden)
	c.Actor = r.Owner
	old := act(r, "SAVE", r.Owner)
	r = transition(t, r, c, "PENDING")
	rejected(t, r, old, ErrConflict)
	rejected(t, r, c, ErrConflict)
	// 校验冻结信息与首指派。
	if r.Frozen != c.Current || r.Assignee != c.Next.Candidates[0].Assignee {
		t.Fatal("未冻结或未指派")
	}
}

// C15、C25 改版使预览失效，已送审单保留旧依据，退回新修订须另行审核。
func TestFlowFrozenBasis(t *testing.T) {
	r := draft()
	c := submission(r)
	c.Current.RuleID++
	rejected(t, r, c, ErrConflict)
	old := pending(t)
	back := act(old, "RETURN", old.Assignee)
	back.Route = route(old.Assignee)
	rejected(t, old, back, ErrInvalid)
	// 有原因方可退回，保留旧日期和旧决定。
	back.Reason = "日期需核实"
	returned := transition(t, old, back, "RETURNED")
	next := transition(t, returned, act(returned, "REVISE", r.Owner), "DRAFT")
	// 不同版本的业务依据必须独立。
	if next.Number != 2 || next.Frozen != (Basis{}) || returned.Frozen != c.Preview {
		t.Fatal("修订未隔离")
	}
	next = transition(t, next, submission(next), "PENDING")
	rejected(t, next, back, ErrConflict)
}

// C16 批准与撤回按两种顺序竞争相同版本。
func TestDecisionOrder(t *testing.T) {
	r := pending(t)
	approve := act(r, "APPROVE", r.Assignee)
	approve.Route = route(r.Assignee)
	withdraw := act(r, "WITHDRAW", r.Owner)
	// 每一条成功路径都使另一条旧命令失效。
	a := transition(t, r, approve, "APPROVED")
	rejected(t, a, withdraw, ErrConflict)
	w := transition(t, r, withdraw, "WITHDRAWN")
	rejected(t, w, approve, ErrConflict)
	// 终审后提供当前版本也不支持直接撤回。
	rejected(t, a, act(a, "WITHDRAW", r.Owner), ErrState)
}

// C16 内存 CAS 仅模拟原单版本条件，不代替数据库并发测试。
func TestDecisionConcurrent(t *testing.T) {
	r := pending(t)
	var record atomic.Pointer[Revision]
	record.Store(&r)
	results := make(chan bool, 2)
	approve := act(r, "APPROVE", r.Assignee)
	approve.Route = route(r.Assignee)
	// 两名操作者争用同一版本。
	for _, c := range []Decision{approve, act(r, "WITHDRAW", r.Owner)} {
		// 双方从同一版本开始。
		go func() {
			next, err := Decide(r, c)
			results <- err == nil && record.CompareAndSwap(&r, &next)
		}()
	}
	// 两个条件写入仅可成功一个。
	first, second := <-results, <-results
	if first == second {
		t.Fatal("条件更新必须恰好一次成功")
	}
}

// C17 送审前无候选保留草稿，中途无人处理则受阻。
func TestFlowMissingRoute(t *testing.T) {
	c := submission(draft())
	c.Next.Candidates = nil
	draftIssue := transition(t, draft(), c, "DRAFT")
	// 预检失败仍必须保留原因。
	if draftIssue.IssueCode == "" || draftIssue.Assignee.valid() {
		t.Fatal("误派待办")
	}
	// 当前节点已通过，但下一节点缺主管。
	c = submission(draft())
	c.Preview.Steps, c.Current.Steps = 2, 2
	r := transition(t, draft(), c, "PENDING")
	advance := act(r, "APPROVE", r.Assignee)
	advance.Route = c.Next
	r = transition(t, r, advance, "BLOCKED")
	// 中途受阻须记录实际节点。
	if r.Step != 2 || r.IssueCode == "" {
		t.Fatal("未记录受阻节点")
	}
}

// blocked 以在途人员失权构造待审受阻。
func blocked(t *testing.T) Revision {
	t.Helper()
	r := pending(t)
	stop := act(r, "SUSPEND", r.Owner)
	stop.Route = route(r.Assignee)
	stop.Route.Candidates = nil
	return transition(t, r, stop, "BLOCKED")
}

// C24 另授权异常退回与恢复互斥，继任人必须有权。
func TestDecisionExceptionalReturn(t *testing.T) {
	r := blocked(t)
	back := act(r, "EXCEPTION_RETURN", distinct(5, "specialist"))
	back.Exceptional = true
	rejected(t, r, back, ErrInvalid)
	back.Reason = "双方离职"
	back.Authorized = false
	rejected(t, r, back, ErrForbidden)
	back.Authorized = true
	out := transition(t, r, back, "RETURNED")
	// 恢复不能覆盖退回，继任未授权也不可发起。
	rejected(t, out, act(r, "REASSIGN", back.Actor), ErrConflict)
	newDraft := act(out, "REVISE", distinct(6, "successor"))
	newDraft.Authorized = false
	rejected(t, out, newDraft, ErrForbidden)
}

// 旧任务代次不能在修复后继续使用。
func TestDecisionReassigned(t *testing.T) {
	r := blocked(t)
	fix := act(r, "REASSIGN", r.Owner)
	fix.Next = route(distinct(2, "reviewer"))
	fresh := transition(t, r, fix, "PENDING")
	approve := act(fresh, "APPROVE", fresh.Assignee)
	approve.Generation = r.Generation
	approve.Route = fix.Next
	rejected(t, fresh, approve, ErrConflict)
	// 即便是新代次仍须核验当前委托人回避。
	approve.Generation = fresh.Generation
	approve.Route.Candidates = []Candidate{via(r.Owner, fresh.Assignee)}
	rejected(t, fresh, approve, ErrForbidden)
}
