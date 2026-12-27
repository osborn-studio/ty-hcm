// 用合成的批准、尝试与签署核验人事执行回查及关闭分流。
package flow

import (
	"strings"
	"testing"
)

// TestPER0017ExecutionResolution 验证同一原指令只能按核实的事实推进。
func TestPER0017ExecutionResolution(t *testing.T) {
	// 回查不派发，批准和未知均不等于实际成功。
	t.Run("Reconcile", checkPersonnelReceipts)
	t.Run("BlockEvidence", checkPersonnelBlocks)
	t.Run("Reblock", checkPersonnelReblock)
	// 正常关闭按业务逐项放行。
	t.Run("MoveCancellation", checkMoveCancellation)
	t.Run("NoShow", checkNoShow)
	t.Run("Exit", checkExitClosure)
	// 异常关闭须重新核实人、事由、全部旧尝试和当次签署。
	t.Run("Independent", checkIndependentClosure)
	t.Run("NeverSent", checkUnsentClosure)
	t.Run("Attempts", checkClosedAttempts)
	t.Run("Signature", checkClosureSignature)
	t.Run("SuccessFirst", checkSuccessBeforeClosure)
}

// personnelSample 用旧执行夹具构造同根、同代的已批准修订。
func personnelSample(business, action string) (Execution, personnelExecutionReview) {
	// 入职和任职沿用原处理方。
	e := ready()
	e.Identity.HandlerCode = "PER_TERM"
	// 入职走独立处理方。
	if business == "ENTRY" {
		e.Identity.HandlerCode = "PER_ENTRY"
	}
	// 签署时复查当前自然人和有效指令。
	key := personnelExecutionBasis{RevisionID: 2, ExecutionID: 3, Generation: 1, Business: business,
		State: e.State, InputDigest: e.Identity.InputDigest, BasisDigest: strings.Repeat("a", 64), Actor: distinct(4, "closer")}
	rev := Revision{State: "APPROVED", Frozen: Basis{Digest: key.InputDigest}}
	// 此时未投递，已查清无其他办理。
	req := command(e, action)
	req.CommandID, req.Reason, req.EvidenceRef = 15, "核准事由", "decision-proof"
	return e, personnelExecutionReview{Current: key, Signed: key, Approval: rev, Request: req,
		Unapplied: true, EmployeeKey: "employee", Excluded: []string{"past", "proposer", "inspector", "lost"}}
}

// personnelStage 构造已投递的待核或有锁定依据的受阻指令。
func personnelStage(state string) (Execution, personnelExecutionReview) {
	// 两次尝试用于检验只关闭最近一次的错误。
	e, p := personnelSample("MOVE", "CHECK")
	e.State, e.Version, e.AttemptNo = state, 6, 2
	p.Current.State, p.Request.ExpectedVersion = state, e.Version
	p.Obstacle, p.Verified, p.NewBlockID = "PER_PERIOD_LOCK", true, 23
	p.ClosedThrough, p.Result = e.AttemptNo, receipt(e, "NOT_APPLIED")
	p.Result.ReceiptKey, p.Result.ResultRef = "", ""
	// 异常终止另需已登记的同代阻碍。
	if state == "BLOCKED" {
		e.IssueCode, e.EvidenceRef = p.Obstacle, p.Result.EvidenceRef
		p.Current.BlockID, p.NewBlockID = p.NewBlockID, 0
		p.Request.Action, p.Request.Permanent = "TERMINATE", true
		p.PriorBasis = strings.Repeat("b", 64)
	}
	// 固定这次签署，后续独立变更当前值。
	p.Signed = p.Current
	return e, p
}

// assertPersonnelResult 逐字段核验唯一允许的执行变更。
func assertPersonnelResult(t *testing.T, e Execution, p personnelExecutionReview, want Execution) {
	t.Helper()
	// 对比原身份、尝试、版本、凭据和终止意图。
	got, err := resolvePersonnelExecution(e, p)
	requireError(t, err, nil)
	// 防止返回正确状态却多次推进版本或漏记凭据。
	if got != want {
		t.Fatalf("执行结果不符，得到 %#v，期望 %#v", got, want)
	}
}

// rejectPersonnelResult 拒绝时不允许出现部分写入或可用的终止意图。
func rejectPersonnelResult(t *testing.T, e Execution, p personnelExecutionReview) {
	t.Helper()
	// 单项和成组反例共用拒绝检查。
	rejectPersonnelCases(t, e, []personnelExecutionReview{p})
}

// assertPersonnelClose 关闭仅递增一次版本并记录本次命令和证明。
func assertPersonnelClose(t *testing.T, e Execution, p personnelExecutionReview) {
	t.Helper()
	// 原尝试和关联键保持不变。
	want := e
	want.State, want.Version, want.IssueCode = "TERMINATED", e.Version+1, ""
	want.TerminateCommandID, want.EvidenceRef = p.Request.CommandID, p.Request.EvidenceRef
	assertPersonnelResult(t, e, p, want)
}

// checkPersonnelReceipts 未知只查，实际成功须有业务事实及匹配回执。
func checkPersonnelReceipts(t *testing.T) {
	// 断线保留待核，不得重派、取消或关闭。
	e, p := personnelStage("CHECKING")
	p.Result, p.Unapplied = receipt(e, "UNKNOWN"), false
	assertPersonnelResult(t, e, p, e)
	// 同一待核指令拒绝所有写动作。
	for _, action := range []string{"DISPATCH", "RESTORE", "CANCEL", "TERMINATE", "BLOCK"} {
		// 即使已获权也不能越过回查。
		p.Request.Action = action
		rejectPersonnelResult(t, e, p)
	}
	// 只有原指令、原尝试可以补成功回执。
	p.Request.Action, p.Result = "CHECK", receipt(e, "APPLIED")
	want := confirm(t, e, p.Result, "APPLIED")
	assertPersonnelResult(t, e, p, want)
	p.Result.ResultRef = ""
	rejectPersonnelResult(t, e, p)
}

// checkPersonnelBlocks 真实阻碍可在到期前登记，旧尝试未封不得登记。
func checkPersonnelBlocks(t *testing.T) {
	// 已投递只能凭确认未生效和封止证据转受阻。
	e, p := personnelStage("CHECKING")
	want := confirm(t, e, p.Result, "BLOCKED")
	want.IssueCode = p.Obstacle
	assertPersonnelResult(t, e, p, want)
	p.Result.Sealed = false
	rejectPersonnelResult(t, e, p)
	// 已核实的锁定可先于原计划日，批准本身不算生效。
	e, p = personnelSample("MOVE", "BLOCK")
	e.DueAt = e.DueAt.AddDate(0, 0, 1)
	p.Obstacle, p.NewBlockID, p.Verified = "PER_PERIOD_LOCK", 23, true
	want = e
	want.State, want.IssueCode, want.EvidenceRef, want.Version = "BLOCKED", p.Obstacle, p.Request.EvidenceRef, e.Version+1
	assertPersonnelResult(t, e, p, want)
	checkMissingBlockProof(t, e, p)
}

// checkPersonnelReblock 已受阻可换新证据，离职仍不得借重记走通用终止。
func checkPersonnelReblock(t *testing.T) {
	e, p := personnelStage("BLOCKED")
	p.Request.Action, p.NewBlockID, p.Obstacle = "BLOCK", 24, "PER_IDENTITY_LOST"
	p.Basis = strings.Repeat("c", 64)
	want := e
	want.Version, want.IssueCode = e.Version+1, p.Obstacle
	assertPersonnelResult(t, e, p, want)
	// 依据未变的重记只是重复登记，其他状态也不因重记放宽。
	checkRepeatedBlock(t, e, p)
	// 原离职可重记最新阻碍，但通用终止始终封闭。
	e, p = personnelStage("BLOCKED")
	p.Current.Business, p.Signed.Business = "EXIT", "EXIT"
	p.Request.Action, p.NewBlockID, p.Obstacle = "BLOCK", 24, "PER_IDENTITY_LOST"
	p.Basis = strings.Repeat("c", 64)
	want = e
	want.Version, want.IssueCode = e.Version+1, p.Obstacle
	assertPersonnelResult(t, e, p, want)
	p.Current.BlockID, p.Signed.BlockID = 24, 24
	p.Request.Action, p.Request.ExpectedVersion, p.NewBlockID = "TERMINATE", want.Version, 0
	rejectPersonnelResult(t, want, p)
}

// checkRepeatedBlock 重记只接受依据确已变化的新证据，同一阻碍不得再次登记。
func checkRepeatedBlock(t *testing.T, e Execution, p personnelExecutionReview) {
	t.Helper()
	// 依据相同、缺原摘要、缺新证据号或当前并无受阻证据，均不得推进版本。
	bad := [4]personnelExecutionReview{p, p, p, p}
	bad[0].Basis = p.PriorBasis
	bad[1].PriorBasis = ""
	bad[2].NewBlockID = 0
	bad[3].Current.BlockID, bad[3].Signed.BlockID = 0, 0
	rejectPersonnelCases(t, e, bad[:])
	checkUnsentReblock(t)
	checkForeignBlock(t)
}

// checkUnsentReblock 从未投递的受阻执行可以重记，但仍须带本次未发起的证明。
func checkUnsentReblock(t *testing.T) {
	t.Helper()
	// 已受阻且零尝试，换为永久失权。
	e, p := personnelSample("MOVE", "BLOCK")
	e.State, e.IssueCode, e.EvidenceRef = "BLOCKED", "PER_PERIOD_LOCK", "block"
	p.Current.State, p.Current.BlockID = e.State, 19
	p.Signed = p.Current
	p.Obstacle, p.Verified, p.NewBlockID = "PER_IDENTITY_LOST", true, 24
	p.Basis, p.PriorBasis = strings.Repeat("c", 64), strings.Repeat("b", 64)
	want := e
	want.Version, want.IssueCode, want.EvidenceRef = e.Version+1, p.Obstacle, p.Request.EvidenceRef
	assertPersonnelResult(t, e, p, want)
	// 没有未发起证明时保留原受阻记录。
	p.Request.EvidenceRef = ""
	rejectPersonnelResult(t, e, p)
}

// checkForeignBlock 未受阻或待核的执行即使带着旧证据号，也不能登记新阻碍。
func checkForeignBlock(t *testing.T) {
	t.Helper()
	// 待生效时唯一差别是当前证据号是否清零。
	e, p := personnelStage("READY")
	e.EvidenceRef = p.Result.EvidenceRef
	p.Current.BlockID, p.Signed.BlockID = 23, 23
	p.Request.Action, p.NewBlockID = "BLOCK", 24
	p.Basis, p.PriorBasis = strings.Repeat("c", 64), strings.Repeat("b", 64)
	rejectPersonnelResult(t, e, p)
	p.Current.BlockID, p.Signed.BlockID, p.PriorBasis = 0, 0, ""
	want := e
	want.State, want.Version, want.IssueCode = "BLOCKED", e.Version+1, p.Obstacle
	assertPersonnelResult(t, e, p, want)
	// 待核只能凭原号回查转受阻，带着旧证据号同样拒绝。
	e, p = personnelStage("CHECKING")
	p.Current.BlockID, p.Signed.BlockID = 23, 23
	p.Request.Action = "CHECK"
	rejectPersonnelResult(t, e, p)
}

// checkMissingBlockProof 逐项去掉实质阻碍、证据或未发起证明。
func checkMissingBlockProof(t *testing.T, e Execution, p personnelExecutionReview) {
	t.Helper()
	// 未到日、仅待核号、无有效依据都不能产生可终止的受阻单。
	bad := [6]personnelExecutionReview{p, p, p, p, p, p}
	bad[0].Verified = false
	bad[1].Obstacle = "WAIT_NUMBER"
	bad[2].NewBlockID = 0
	bad[3].Request.EvidenceRef = ""
	bad[4].Unapplied = false
	bad[5].Request.Action, bad[5].Request.Permanent = "TERMINATE", true
	rejectPersonnelCases(t, e, bad[:])
}

// checkMoveCancellation 两人各自有权，代理与本人均须回避。
func checkMoveCancellation(t *testing.T) {
	// 尚待生效可双人取消。
	e, p := personnelSample("MOVE", "CANCEL")
	p.Proposer, p.ProposerAuthorized = distinct(5, "proposer"), true
	assertPersonnelClose(t, e, p)
	// 同人换号、本人、代理交叉及两方失权均不能取消。
	for _, person := range []string{"employee", "closer", ""} {
		// 更换账号不能改变自然人。
		bad := p
		bad.Proposer.PersonKey = person
		rejectPersonnelResult(t, e, bad)
	}
	p.ProposerPrincipal = "closer"
	rejectPersonnelResult(t, e, p)
	p.ProposerPrincipal, p.ProposerAuthorized = "", false
	rejectPersonnelResult(t, e, p)
	p.ProposerAuthorized, p.Request.Authorized = true, false
	rejectPersonnelResult(t, e, p)
}

// checkNoShow 只接受已核明确未报到的入职，不向其他业务开放。
func checkNoShow(t *testing.T) {
	// 已报到、存在争议或号尽时不能确认未入职。
	e, p := personnelSample("ENTRY", "NO_SHOW")
	rejectPersonnelResult(t, e, p)
	p.NoShowVerified = true
	assertPersonnelClose(t, e, p)
	// 员工本人或跨业务操作均拒绝。
	p.EmployeeKey = "closer"
	rejectPersonnelResult(t, e, p)
	p.EmployeeKey, p.Request.Action = "employee", "CANCEL"
	p.Proposer, p.ProposerAuthorized = distinct(5, "proposer"), true
	rejectPersonnelResult(t, e, p)
	e, p = personnelSample("MOVE", "NO_SHOW")
	p.NoShowVerified = true
	rejectPersonnelResult(t, e, p)
}

// checkExitClosure 原离职仅接受实际取消或合法的已批替代。
func checkExitClosure(t *testing.T) {
	// 原单待办和受阻均可由重新审批并已生效的取消关闭。
	e, p := personnelSample("EXIT", "CANCEL_EXIT")
	rejectPersonnelResult(t, e, p)
	p.ExitCancellationApplied = true
	assertPersonnelClose(t, e, p)
	// 原离职不走通用终止，也不能把替代审批当作取消。
	e, p = personnelStage("BLOCKED")
	p.Current.Business = "EXIT"
	p.Signed = p.Current
	rejectPersonnelResult(t, e, p)
	p.Request.Action, p.ExitCancellationApplied = "CANCEL_EXIT", true
	assertPersonnelClose(t, e, p)
	p.Request.Action, p.ExitCancellationApplied = "REPLACE", false
	rejectPersonnelResult(t, e, p)
	p.ReplacementApproved = true
	assertPersonnelClose(t, e, p)
	p.Request.Permanent = false
	rejectPersonnelResult(t, e, p)
}

// checkIndependentClosure 已受阻不得绕回正常取消，处置人须独立且仍有权。
func checkIndependentClosure(t *testing.T) {
	// 只有已挂接有效证据且无法恢复的阻碍才准异常终止。
	e, p := personnelStage("BLOCKED")
	assertPersonnelClose(t, e, p)
	// 按自然人逐项排除历次参与人和自行认定失权者。
	for _, key := range []string{"employee", e.InitiatorKey, "past", "proposer", "inspector", "lost"} {
		// 即使换成员号且本次签署一致也应拒绝。
		bad := p
		bad.Current.Actor = distinct(6, key)
		bad.Signed = bad.Current
		rejectPersonnelResult(t, e, bad)
	}
	// 委托不能规避本人限制。
	p.Current.PrincipalKey = "past"
	p.Signed = p.Current
	rejectPersonnelResult(t, e, p)
	checkInvalidTermination(t)
}

// checkInvalidTermination 解锁、待核、暂失权或签署者失权均使处置失效。
func checkInvalidTermination(t *testing.T) {
	// 同一已核阻碍逐项改变关闭条件。
	e, p := personnelStage("BLOCKED")
	bad := [9]personnelExecutionReview{p, p, p, p, p, p, p, p, p}
	bad[0].Verified = false
	bad[1].Request.Permanent = false
	bad[2].Request.Authorized = false
	bad[3].Request.Reason = " "
	bad[4].Request.EvidenceRef = ""
	// 不得冒用新事由或改走普通双人取消。
	bad[5].Obstacle = "PER_NUMBER_EXHAUSTED"
	bad[6].Request.Action, bad[6].Proposer, bad[6].ProposerAuthorized = "CANCEL", distinct(7, "other"), true
	bad[7].Current.BlockID, bad[7].Signed.BlockID = 0, 0
	bad[8].Excluded = nil
	rejectPersonnelCases(t, e, bad[:])
}

// rejectPersonnelCases 独立核验每一个反例，保留出错项编号。
func rejectPersonnelCases(t *testing.T, e Execution, cases []personnelExecutionReview) {
	t.Helper()
	// 分别从同一原始执行开始，避免反例互相影响。
	for i, p := range cases {
		// 每项均须明确拒绝并完整保留原指令。
		got, err := resolvePersonnelExecution(e, p)
		// 失败时标记异常对应的动作和序号。
		if err == nil || got != e {
			t.Fatalf("反例 %d 错误放行 %s 或改变原指令，结果 %#v，错误 %v", i, p.Request.Action, got, err)
		}
	}
}

// checkClosedAttempts 最近一项封止也不能代替全部旧尝试的核实。
func checkClosedAttempts(t *testing.T) {
	// 在途、未核、旧代回执和已成功都不能作为关闭依据。
	e, p := personnelStage("BLOCKED")
	bad := [8]personnelExecutionReview{p, p, p, p, p, p, p, p}
	bad[0].Unapplied = false
	bad[1].ClosedThrough--
	bad[2].Result.Sealed = false
	bad[3].Result.AttemptNo--
	// 不得用其他义务或未知结果冒充本单未办证明。
	bad[4].Result.Identity.EffectKey = "different"
	bad[5].Result.Outcome = "UNKNOWN"
	bad[6].Result.Outcome = "APPLIED"
	bad[7].Result.EvidenceRef = ""
	rejectPersonnelCases(t, e, bad[:])
	e.EvidenceRef = ""
	rejectPersonnelResult(t, e, p)
}

// checkClosureSignature 同因再锁、换绑、换代和改期均须重新签署。
func checkClosureSignature(t *testing.T) {
	// 保持事由相同，逐项破坏原签署关联。
	e, p := personnelStage("BLOCKED")
	bad := [10]personnelExecutionReview{p, p, p, p, p, p, p, p, p, p}
	bad[0].Current.BlockID++
	bad[1].Current.Generation++
	bad[2].Request.ExpectedVersion--
	bad[3].Current.Actor.BindingID++
	bad[4].Current.BasisDigest = strings.Repeat("b", 64)
	// 原批准、指令和处置依据须相互一致。
	bad[5].Approval.Frozen.Digest = strings.Repeat("2", 64)
	bad[6].Approval.State = "BLOCKED"
	bad[7].Signed.RevisionID++
	bad[8].Signed.ExecutionID++
	bad[9].Signed.InputDigest = strings.Repeat("3", 64)
	rejectPersonnelCases(t, e, bad[:])
	checkInvalidInstruction(t, e, p)
}

// checkInvalidInstruction 即使签署与当前快照相等也要独立校验原批准和业务。
func checkInvalidInstruction(t *testing.T, e Execution, p personnelExecutionReview) {
	t.Helper()
	// 双方一起使用错误摘要、错误业务或旧状态仍不可放行。
	bad := [6]personnelExecutionReview{p, p, p, p, p, p}
	bad[0].Current.InputDigest = strings.Repeat("4", 64)
	bad[1].Current.BasisDigest = "invalid"
	bad[2].Current.Business = "ENTRY"
	bad[3].Current.Business = "OTHER"
	bad[4].Current.State = "READY"
	bad[5].Current.Generation = 0
	// 同步签署，隔离错配之外的校验。
	for i := range bad {
		// 模拟签署和锁内记录同错。
		bad[i].Signed = bad[i].Current
	}
	rejectPersonnelCases(t, e, bad[:])
}

// checkSuccessBeforeClosure 回查先发现成功，只补回执，重复核实不递增版本。
func checkSuccessBeforeClosure(t *testing.T) {
	// 旧通用封止期间也可能查到先前已生效。
	e, p := personnelStage("BLOCKED")
	e.TerminateCommandID = 28
	p.Request.Action, p.Result, p.Unapplied = "CHECK", receipt(e, "APPLIED"), false
	done := confirm(t, e, p.Result, "APPLIED")
	assertPersonnelResult(t, e, p, done)
	// 旧签署不再有效，同一成功回执只读。
	p.Current.State, p.Request.ExpectedVersion = done.State, done.Version
	p.Signed = p.Current
	assertPersonnelResult(t, done, p, done)
	p.Request.Action, p.Unapplied = "TERMINATE", true
	rejectPersonnelResult(t, done, p)
}

// checkUnsentClosure 未发起也要先记受阻，再用当前阻碍核实关闭。
func checkUnsentClosure(t *testing.T) {
	// 调入已核号尽，尚未尝试且已查清没有其他办理。
	e, p := personnelSample("TRANSFER", "TERMINATE")
	e.State, e.IssueCode, e.EvidenceRef = "BLOCKED", "PER_NUMBER_EXHAUSTED", "block"
	p.Current.State, p.Current.BlockID = e.State, 19
	p.Signed = p.Current
	p.Request.Permanent, p.Verified, p.Obstacle = true, true, e.IssueCode
	assertPersonnelClose(t, e, p)
	// 未发起也要核实结果，临时依赖缺失没有终止资格。
	p.Unapplied = false
	rejectPersonnelResult(t, e, p)
	p.Unapplied = true
	p.Obstacle, e.IssueCode = "PER_DEPENDENCY", "PER_DEPENDENCY"
	rejectPersonnelResult(t, e, p)
}
