// 复用平台 Decide 和原候选判定，验证真实任务应保存的步骤、代次和版本。
package flow

import "testing"

// TestPER0015PoolProgress 两步按同一修订推进，第一步不能提前建立终审结果。
func TestPER0015PoolProgress(t *testing.T) {
	p := crossPool0015(storeTransfer)
	r := draft()
	c := submission(r)
	c.Current.Steps, c.Preview.Steps = 2, 2
	c.Pool = &PersonnelPool{approvalPool: p}
	// 接收和终审必须都有合格来源，不挑出单一审批人。
	r = transition(t, r, c, "PENDING")
	if r.Assignee != (Actor{}) || r.Step != 1 || r.Generation != 1 || r.Submitter != r.Owner {
		t.Fatal("未由原单打开首代接收池")
	}
	// 跳步不能用终审来源抢接收任务。
	c = poolDecision0015(p, r)
	c.Pool.Step = 2
	rejected(t, r, c, ErrConflict)
	progress0015(t, r, p)
}

// poolDecision0015 锁内组装真实身份和当前所见的一条来源。
func poolDecision0015(p approvalPool, r Revision) Decision {
	p.revision = r
	c := choice0015(p, int(r.Step), 0)
	c.Pool = &PersonnelPool{approvalPool: p, Step: r.Step, SourceKey: "first"}
	return c
}

// progress0015 两步的同一人须重新按第二步资格办理。
func progress0015(t *testing.T, r Revision, p approvalPool) {
	first := poolDecision0015(p, r)
	next := transition(t, r, first, "PENDING")
	if next.Step != 2 || next.Generation != 1 || next.Assignee != (Actor{}) {
		t.Fatal("接收后没有进入审批首代")
	}
	// 旧决定以及缺少第一步审批记录的决定都不生效。
	rejected(t, next, first, ErrConflict)
	rejected(t, next, poolDecision0015(p, next), ErrState)
	p.received = true
	p.steps[0].sources = nil
	transition(t, next, poolDecision0015(p, next), "APPROVED")
}

// TestPER0015PoolSubmission 提交时不能只检查首步或把无人入职任务交给不可查看者。
func TestPER0015PoolSubmission(t *testing.T) {
	r := draft()
	c := submission(r)
	p := pool0015(entryApproval)
	p.steps[0].sources[0].viewSet = ""
	c.Pool = &PersonnelPool{approvalPool: p}
	rejected(t, r, c, ErrForbidden)
	// 第二步无人，第一步也不生成。
	p = crossPool0015(otherStorePost)
	p.steps[1].sources = nil
	c.Current.Steps, c.Preview.Steps = 2, 2
	c.Pool = &PersonnelPool{approvalPool: p}
	rejected(t, r, c, ErrNoApprover)
}

// TestPER0015PoolRecovery 能处理时不换人，原有人都看不了入职原件也必须重查。
func TestPER0015PoolRecovery(t *testing.T) {
	p := pool0015(entryApproval)
	r := p.revision
	c := act(r, "SUSPEND", distinct(20, "handler"))
	c.Route = p.resolution(p.steps[0])
	c.Pool = &PersonnelPool{approvalPool: p, Step: 1}
	rejected(t, r, c, ErrState)
	// 只有未分派的新授权可以看原件，不暂停，能直接按理由换代。
	fresh := p.steps[0].sources[0]
	fresh.generation = 2
	c.Pool.recheck = []approvalSource{fresh}
	p.steps[0].sources[0].viewSet = ""
	rejected(t, r, c, ErrState)
	c.Action = "REASSIGN"
	rejected(t, r, c, ErrInvalid)
	c.Reason = "原审批人失权"
	next := transition(t, r, c, "PENDING")
	if next.Generation != 2 || next.Step != 1 || next.Assignee != (Actor{}) {
		t.Fatal("原步骤没有按新代组池")
	}
}

// TestPER0015PoolBlocked 没有任何可看件的人时，须先暂停，再由独立者核实仍无人。
func TestPER0015PoolBlocked(t *testing.T) {
	p := pool0015(entryApproval)
	p.steps[0].sources[0].viewSet = ""
	c := act(p.revision, "SUSPEND", distinct(20, "handler"))
	c.Route = p.resolution(p.steps[0])
	c.Pool = &PersonnelPool{approvalPool: p, Step: 1}
	r := transition(t, p.revision, c, "BLOCKED")
	// 无人不是处置授权，独立处置者也需要确认当前仍无人。
	c.Action, c.ExpectedVersion, c.Reason = "EXCEPTION_RETURN", r.Version, "核实缺人"
	rejected(t, r, c, ErrForbidden)
	c.Exceptional = true
	transition(t, r, c, "RETURNED")
	c.Actor = distinct(33, "past")
	rejected(t, r, c, ErrForbidden)
	c.Actor = distinct(20, "handler")
	src := p.steps[0].sources[0]
	src.generation, src.viewSet = 2, "original"
	c.Pool.recheck = []approvalSource{src}
	rejected(t, r, c, ErrState)
	c.Action = "REASSIGN"
	transition(t, r, c, "PENDING")
}

// TestPER0015ReceiveBlocked 接收获准时后续已无人，保留已处理的一步。
func TestPER0015ReceiveBlocked(t *testing.T) {
	p := crossPool0015(temporarySupport)
	p.steps[1].sources = nil
	r := transition(t, p.revision, poolDecision0015(p, p.revision), "BLOCKED")
	if r.Step != 2 || r.Generation != 1 || r.IssueCode == "" {
		t.Fatal("接收后重走了第一步")
	}
}
