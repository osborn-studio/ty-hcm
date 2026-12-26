// 人事审批池只用合成身份和冻结快照，旧组织审批继续单人指派。
package flow

import "testing"

// TestPER0015ApprovalPool 逐项验证资格，不模拟持久化抢占或业务执行。
func TestPER0015ApprovalPool(t *testing.T) {
	// 送审逐步检查，实办只看已开放节点。
	t.Run("Steps", checkSteps0015)
	t.Run("Receipt", checkReceipt0015)
	t.Run("Organization", checkOrganization0015)
	t.Run("Snapshot", checkSnapshot0015)
	// 所有候选逐来源核权，禁止本人和委托链自审。
	t.Run("Participants", checkPeople0015)
	t.Run("Delegation", checkDelegation0015)
	t.Run("Sources", checkSources0015)
	// 入职送审须能核看，决定须已核看。
	t.Run("Documents", checkDocuments0015)
	t.Run("ViewScope", checkViewScope0015)
	// 切账、竞争和重派均服从原修订的状态与版本。
	t.Run("Competition", checkCompetition0015)
	t.Run("Claim", checkClaim0015)
	t.Run("Generation", checkGeneration0015)
}

// pool0015 沿用旧例的经办、身份和规则，准备第一步待办快照。
func pool0015(kind approvalKind) approvalPool {
	r := draft()
	r.State, r.Step, r.Generation = "PENDING", 1, 1
	r.Submitter, r.Frozen = distinct(7, "submitter"), submission(r).Current
	// 共用企业、账套和对象，节点按冻结顺序单独装配。
	a, b := distinct(2, "reviewer"), distinct(3, "other")
	base := route(a)
	base.BusinessCode, base.NodeCode, base.Candidates = "PER", "", nil
	// 两个独立来源，第一人可看全套原件。
	step := approvalStep{nodeCode: "review", sources: []approvalSource{
		{candidate: direct(a), key: "first", generation: 1, viewSet: "originals"},
		{candidate: direct(b), key: "second", generation: 1},
	}}
	return approvalPool{revision: r, base: base, kind: kind, employee: "employee",
		history: []approvalParty{{actorKey: "past", principalKey: "applicant"}}, steps: []approvalStep{step}}
}

// crossPool0015 准备同一人有接收权和审批权的跨店单。
func crossPool0015(kind approvalKind) approvalPool {
	p := pool0015(kind)
	p.revision.Frozen.Steps = 2
	// 接收来源独立于审批来源。
	first := approvalStep{nodeCode: "receive", receiving: true, sources: []approvalSource{p.steps[0].sources[0]}}
	p.steps = append([]approvalStep{first}, p.steps...)
	return p
}

// choice0015 按指定步骤的一条真实候选来源构造决定。
func choice0015(p approvalPool, step, index int) Decision {
	node := p.steps[step-1]
	c := act(p.revision, "APPROVE", node.sources[index].candidate.Assignee)
	// 决定只提供所见范围和目标，不提供候选列表。
	c.Route = p.base
	c.Route.NodeCode = node.nodeCode
	return c
}

// expect0015 核对精确拒绝原因，避免其他失败掩盖越权。
func expect0015(t *testing.T, got, want error) {
	t.Helper()
	// 每条拒绝路径均需命中对应原因。
	if got != want {
		t.Fatalf("资格判定得到 %v，期望 %v", got, want)
	}
}

// submit0015 送审失败时指出缺人的节点，整条路线无效则不指向某一步。
func submit0015(t *testing.T, p approvalPool, missing int32, want error) {
	t.Helper()
	step, err := p.checkSubmission()
	expect0015(t, err, want)
	// 防止只验证当前一步或误报缺员位置。
	if step != missing {
		t.Fatalf("缺人步骤得到 %d，期望 %d", step, missing)
	}
}

// checkSteps0015 仅三类跨店事项须先接收，两步都有人才可送审。
func checkSteps0015(t *testing.T) {
	submit0015(t, pool0015(singleApproval), 0, nil)
	submit0015(t, pool0015(0), 0, ErrInvalid)
	// 拒绝跳过接收，也拒绝缺少任一步的候选。
	for _, kind := range []approvalKind{storeTransfer, otherStorePost, temporarySupport} {
		submit0015(t, pool0015(kind), 0, ErrInvalid)
		p := crossPool0015(kind)
		submit0015(t, p, 0, nil)
		p.steps[1].sources = nil
		submit0015(t, p, 2, ErrNoApprover)
		p.steps[0].sources = nil
		submit0015(t, p, 1, ErrNoApprover)
	}
	// 禁止普通事项加接收、审批在接收之前。
	submit0015(t, crossPool0015(singleApproval), 0, ErrInvalid)
	p := crossPool0015(storeTransfer)
	p.steps[0], p.steps[1] = p.steps[1], p.steps[0]
	submit0015(t, p, 0, ErrInvalid)
}

// checkReceipt0015 当前步与接收记录须一致，同一合格人可依次办理。
func checkReceipt0015(t *testing.T) {
	p := crossPool0015(storeTransfer)
	first, last := choice0015(p, 1, 0), choice0015(p, 2, 0)
	expect0015(t, p.checkDecision(first, 1, "first"), nil)
	expect0015(t, p.checkDecision(last, 2, "first"), ErrConflict)
	expect0015(t, p.checkDecision(last, 1, "first"), ErrConflict)
	// 即使步号已变也需要实际接收依据，已办步失权不重走。
	p.revision.Step = 2
	expect0015(t, p.checkDecision(last, 2, "first"), ErrState)
	p.received, p.steps[0].sources = true, nil
	expect0015(t, p.checkDecision(last, 2, "first"), nil)
	expect0015(t, p.checkDecision(first, 1, "first"), ErrConflict)
	// 超出冻结步数的目标不属于人事审批。
	p.steps = append(p.steps, p.steps[1])
	p.revision.Frozen.Steps = 3
	submit0015(t, p, 0, ErrInvalid)
}

// checkOrganization0015 人事池拒绝组织业务及旧单人任务。
func checkOrganization0015(t *testing.T) {
	p := pool0015(singleApproval)
	c := choice0015(p, 1, 0)
	p.base.BusinessCode = "ORG"
	submit0015(t, p, 0, ErrInvalid)
	// 旧解析仍拒绝歧义，单独指派不能冒充开放候选池。
	org := p.base
	org.NodeCode, org.Candidates = "review", []Candidate{direct(c.Actor), p.steps[0].sources[1].candidate}
	_, err := Resolve(org)
	expect0015(t, err, ErrAmbiguous)
	p.base.BusinessCode, p.revision.Assignee = "PER", c.Actor
	expect0015(t, p.checkDecision(c, 1, "first"), ErrState)
}

// agent0015 沿用旧委托样例，仅把业务范围改为人事。
func agent0015(principal, agent Actor) Candidate {
	c := via(principal, agent)
	c.Delegation.BusinessCode = "PER"
	return c
}

// checkPeople0015 命中回避链中任一身份，换账号或互换委托方向均不能入池。
func checkPeople0015(t *testing.T) {
	p := pool0015(singleApproval)
	a := distinct(9, "independent")
	// 历次经办与提出人含当时被代理人，另查本次提交人和员工本人。
	for _, key := range []string{"creator", "submitter", "employee", "past", "applicant"} {
		other := distinct(88, key)
		// 无论本人直接办理还是借任一方代理都不得出现于待办。
		for _, c := range []Candidate{direct(other), agent0015(a, other), agent0015(other, a)} {
			p.steps[0].sources[0].candidate = c
			expect0015(t, p.checkDecision(choice0015(p, 1, 0), 1, "first"), ErrForbidden)
			expect0015(t, p.checkDecision(choice0015(p, 1, 1), 1, "second"), nil)
		}
	}
	// 自然人记录不完整不得默认为无冲突。
	p.history[0].actorKey = ""
	submit0015(t, p, 0, ErrInvalid)
}

// checkDelegation0015 当前实办与委托资格逐一验证。
func checkDelegation0015(t *testing.T) {
	p := pool0015(singleApproval)
	source := &p.steps[0].sources[0]
	source.candidate = agent0015(distinct(8, "manager"), distinct(9, "agent"))
	c := choice0015(p, 1, 0)
	expect0015(t, p.checkDecision(c, 1, "first"), nil)
	// 各方失权、越账套和到期都不允许代理。
	source.candidate.PrincipalAllowed = false
	expect0015(t, p.checkDecision(c, 1, "first"), ErrForbidden)
	source.candidate.PrincipalAllowed, source.candidate.AssigneeAllowed = true, false
	expect0015(t, p.checkDecision(c, 1, "first"), ErrForbidden)
	source.candidate.AssigneeAllowed = true
	// 核准委托的账套和时限必须同时命中。
	source.candidate.Delegation.BookID++
	expect0015(t, p.checkDecision(c, 1, "first"), ErrForbidden)
	source.candidate.Delegation.BookID--
	source.candidate.Delegation.End = p.base.At
	expect0015(t, p.checkDecision(c, 1, "first"), ErrForbidden)
}

// checkSources0015 同人多来源不拼接，撤掉代理不影响其直接权限。
func checkSources0015(t *testing.T) {
	p := pool0015(singleApproval)
	c := choice0015(p, 1, 0)
	rows := p.steps[0].sources
	rows[1].candidate = agent0015(distinct(8, "manager"), c.Actor)
	expect0015(t, p.checkDecision(c, 1, "second"), nil)
	// 旧委托不再有资格，仍有有效来源时不可整步换人。
	rows[1].candidate.Delegation.Approved = false
	expect0015(t, p.checkDecision(c, 1, "second"), ErrForbidden)
	expect0015(t, p.checkDecision(c, 1, "first"), nil)
	expect0015(t, p.checkDecision(c, 1, ""), ErrInvalid)
	// 不得借其他实办人的来源或沿用旧绑定。
	c.Actor.BindingID++
	expect0015(t, p.checkDecision(c, 1, "first"), ErrForbidden)
}

// checkDocuments0015 有权查看即可送审，但实际同意者必须本人看完全部原件。
func checkDocuments0015(t *testing.T) {
	p := pool0015(entryApproval)
	first, second := choice0015(p, 1, 0), choice0015(p, 1, 1)
	submit0015(t, p, 0, nil)
	expect0015(t, p.checkDecision(first, 1, "first"), ErrIncomplete)
	expect0015(t, p.checkDecision(second, 1, "second"), ErrForbidden)
	// 核看限制适用于同意，不能阻止获权者退回。
	second.Action, second.Reason = "RETURN", "材料不全"
	expect0015(t, p.checkDecision(second, 1, "second"), nil)
	// 全部无原件权限，或唯一可看者须回避时均不受理。
	rows := p.steps[0].sources
	rows[0].viewSet = ""
	submit0015(t, p, 1, ErrForbidden)
	rows[0].viewSet, rows[0].candidate = "originals", direct(distinct(88, p.employee))
	submit0015(t, p, 1, ErrForbidden)
}

// view0015 表示本来源完成全部必看件的授权、返回和核看。
func view0015(c Decision) approvalView {
	return approvalView{actor: c.Actor, sourceKey: "first", number: c.Number, generation: c.Generation, setDigest: "originals"}
}

// checkViewScope0015 逐件三阶段核看由调用方汇总，拒绝错人、缺件或过期证明。
func checkViewScope0015(t *testing.T) {
	p := pool0015(entryApproval)
	c := choice0015(p, 1, 0)
	s := &p.steps[0].sources[0]
	s.viewed = view0015(c)
	expect0015(t, p.checkDecision(c, 1, "first"), nil)
	// 本人和委托来源均须匹配。
	s.viewed.actor = choice0015(p, 1, 1).Actor
	expect0015(t, p.checkDecision(c, 1, "first"), ErrIncomplete)
	s.viewed = view0015(c)
	s.viewed.sourceKey = "second"
	expect0015(t, p.checkDecision(c, 1, "first"), ErrIncomplete)
	// 换修订或必看清单变动均须重新核看。
	s.viewed = view0015(c)
	s.viewed.number++
	expect0015(t, p.checkDecision(c, 1, "first"), ErrIncomplete)
	s.viewed = view0015(c)
	s.viewSet = "new-set"
	expect0015(t, p.checkDecision(c, 1, "first"), ErrIncomplete)
}

// checkCompetition0015 两人均可竞争，换账、换范围或抢占后旧版本失效。
func checkCompetition0015(t *testing.T) {
	p := pool0015(singleApproval)
	a, b := choice0015(p, 1, 0), choice0015(p, 1, 1)
	expect0015(t, p.checkDecision(a, 1, "first"), nil)
	expect0015(t, p.checkDecision(b, 1, "second"), nil)
	expect0015(t, p.checkDecision(a, 1, "second"), ErrForbidden)
	// 切换企业或账套不能沿用同号单据，范围变化也拒绝。
	a.Route.BookID++
	expect0015(t, p.checkDecision(a, 1, "first"), ErrForbidden)
	a.Route.BookID, a.Route.TenantID = p.base.BookID, p.base.TenantID+1
	expect0015(t, p.checkDecision(a, 1, "first"), ErrForbidden)
	a.Route.TenantID, a.Route.ScopeKey = p.base.TenantID, "elsewhere"
	expect0015(t, p.checkDecision(a, 1, "first"), ErrForbidden)
	// 以仓储已成功写入首人决定后的快照核对迟到请求。
	p.revision.Version++
	expect0015(t, p.checkDecision(b, 1, "second"), ErrConflict)
	p.revision.State, b.ExpectedVersion = "APPROVED", p.revision.Version
	expect0015(t, p.checkDecision(b, 1, "second"), ErrState)
}

// checkGeneration0015 失权时只剔除该来源，全部失效需原规则重查，换代后不能复用旧证明。
func checkGeneration0015(t *testing.T) {
	p := pool0015(entryApproval)
	c := choice0015(p, 1, 0)
	rows := p.steps[0].sources
	rows[0].viewed = view0015(c)
	// 先失去全部候选资格，再重派给重新获得资格的同一人。
	rows[0].candidate.AssigneeAllowed, rows[1].candidate.AssigneeAllowed = false, false
	expect0015(t, p.checkDecision(c, 1, "first"), ErrNoApprover)
	rows[0].candidate.AssigneeAllowed = true
	p.revision.Generation++
	expect0015(t, p.checkDecision(c, 1, "first"), ErrConflict)
	c.Generation++
	expect0015(t, p.checkDecision(c, 1, "first"), ErrNoApprover)
	// 新行可以入池，须重新逐件核看。
	rows[0].generation++
	expect0015(t, p.checkDecision(c, 1, "first"), ErrIncomplete)
	rows[0].viewed.generation++
	expect0015(t, p.checkDecision(c, 1, "first"), nil)
}

// checkSnapshot0015 冻结步数、身份和来源必须能唯一还原。
func checkSnapshot0015(t *testing.T) {
	p := crossPool0015(otherStorePost)
	p.revision.Frozen.Steps = 1
	submit0015(t, p, 0, ErrInvalid)
	// 节点不能重名或重复接收。
	p.revision.Frozen.Steps = 2
	p.steps[1].receiving = true
	submit0015(t, p, 0, ErrInvalid)
	p.steps[1].receiving, p.steps[1].nodeCode = false, "receive"
	submit0015(t, p, 0, ErrInvalid)
	// 本人键缺失或重复来源都不能形成可信池。
	p = pool0015(singleApproval)
	p.employee = ""
	submit0015(t, p, 0, ErrInvalid)
	p.employee = "employee"
	p.steps[0].sources[1] = p.steps[0].sources[0]
	submit0015(t, p, 1, ErrAmbiguous)
}

// checkClaim0015 旧修订、无权、错误动作和暂停状态不能抢办。
func checkClaim0015(t *testing.T) {
	p := pool0015(singleApproval)
	c := choice0015(p, 1, 0)
	c.Number++
	expect0015(t, p.checkDecision(c, 1, "first"), ErrConflict)
	c.Number, c.Authorized = p.revision.Number, false
	expect0015(t, p.checkDecision(c, 1, "first"), ErrForbidden)
	// 仅允许当前待办的同意或退回资格判定。
	c.Authorized, c.Action = true, "REASSIGN"
	expect0015(t, p.checkDecision(c, 1, "first"), ErrState)
	c.Action, p.revision.State = "APPROVE", "BLOCKED"
	expect0015(t, p.checkDecision(c, 1, "first"), ErrState)
	// 恢复时若没有有效代次，不得放行。
	p.revision.State, p.revision.Generation, c.Generation = "PENDING", 0, 0
	expect0015(t, p.checkDecision(c, 1, "first"), ErrState)
}
