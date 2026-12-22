// 业务执行、回执及失权恢复测试。
package flow

import (
	"strings"
	"testing"
	"time"
)

// ready 代表已批准且可以在指定时刻执行的一笔唯一义务。
func ready() Execution {
	id := Effect{TenantID: 1, BookID: 12, HandlerCode: "move", InstructionKey: "instruction",
		EffectKey: "duty", InputDigest: strings.Repeat("1", 64)}
	return Execution{Version: 1, Identity: id, State: "READY", InitiatorKey: "original", DueAt: at}
}

// command 模拟锁内重验后的授权快照。
func command(e Execution, action string) Command {
	return Command{ExpectedVersion: e.Version, Authorized: true, InitiatorKey: e.InitiatorKey, Eligible: true, Action: action, At: at}
}

// receipt 复制当前原指令、义务键和尝试，附核对证据。
func receipt(e Execution, outcome string) Receipt {
	return Receipt{Identity: e.Identity, AttemptNo: e.AttemptNo, Outcome: outcome, Sealed: true,
		ReceiptKey: "receipt", ResultRef: "fact", EvidenceRef: "proof"}
}

// execute 验证原指令不变及预期状态。
func execute(t *testing.T, e Execution, c Command, want string) Execution {
	t.Helper()
	next, err := Execute(e, c)
	requireError(t, err, nil)
	// 执行记录只推进一次版本。
	if next.Identity != e.Identity || next.State != want || next.Version != e.Version+1 {
		t.Fatalf("异常执行结果 %#v", next)
	}
	return next
}

// confirm 断言一笔已核回执的转换结果。
func confirm(t *testing.T, e Execution, r Receipt, want string) Execution {
	t.Helper()
	next, err := ApplyReceipt(e, r)
	requireError(t, err, nil)
	// 回执不得改变业务标识。
	if next.State != want || next.Identity != e.Identity {
		t.Fatalf("异常回执 %#v", next)
	}
	return next
}

// rejectExecution 检查意图互斥且失败无状态变化。
func rejectExecution(t *testing.T, e Execution, c Command, want error) {
	t.Helper()
	next, err := Execute(e, c)
	requireError(t, err, want)
	// 指令不被部分修改。
	if next != e {
		t.Fatal("拒绝修改了执行指令")
	}
}

// rejectReceipt 不得以异常证明推进或回退。
func rejectReceipt(t *testing.T, e Execution, r Receipt) {
	t.Helper()
	next, err := ApplyReceipt(e, r)
	// 非法凭据不能落地。
	if err == nil || next != e {
		t.Fatal("接受了无效回执")
	}
}

// C09 仅已到期且当前资格满足条件的原身份可执行或恢复。
func TestExecutionDisabled(t *testing.T) {
	e := ready()
	c := command(e, "DISPATCH")
	c.At = at.Add(-time.Second)
	rejectExecution(t, e, c, ErrState)
	c.At, c.Eligible = at, false
	stopped := execute(t, e, c, "BLOCKED")
	// 未发送时没有尝试，更换自然人不能恢复。
	if stopped.AttemptNo != 0 {
		t.Fatal("不该投递")
	}
	verifyRecovery(t, stopped)
}

// verifyRecovery 检查恢复人员及首次登记。
func verifyRecovery(t *testing.T, stopped Execution) {
	t.Helper()
	restore := command(stopped, "RESTORE")
	restore.InitiatorKey = "replacement"
	rejectExecution(t, stopped, restore, ErrForbidden)
	e := execute(t, stopped, command(stopped, "RESTORE"), "READY")
	e = execute(t, e, command(e, "DISPATCH"), "CHECKING")
	// 仅实际提交时登记尝试。
	if e.AttemptNo != 1 {
		t.Fatal("尝试次数有误")
	}
}

// checking 通过真实规则进入待核状态，模拟已投递后断线。
func checking(t *testing.T) Execution {
	t.Helper()
	e := ready()
	return execute(t, e, command(e, "DISPATCH"), "CHECKING")
}

// C19、C20 状态不明只回查。确认后重复消息不能重写状态。
func TestReceiptUnknown(t *testing.T) {
	e := checking(t)
	after := confirm(t, e, receipt(e, "UNKNOWN"), "CHECKING")
	// 未知时不推进状态。
	if e != after {
		t.Fatal("未知结果改变业务状态")
	}
	// 所有写入动作均被拒绝。
	for _, action := range []string{"DISPATCH", "RESTORE", "TERMINATE"} {
		// 即便换请求号也不能再执行。
		rejectExecution(t, e, command(e, action), ErrState)
	}
	returnResult(t, e)
}

// returnResult 已生效的原指令只允许回读完全相同的成功回执。
func returnResult(t *testing.T, e Execution) {
	t.Helper()
	// 同一成功证明只读已确认结果。
	done := confirm(t, e, receipt(e, "APPLIED"), "APPLIED")
	// 幂等回执不得递增版本。
	if confirm(t, done, receipt(e, "APPLIED"), "APPLIED") != done {
		t.Fatal("重复生效")
	}
	bad := receipt(e, "APPLIED")
	bad.ReceiptKey = "conflict"
	rejectReceipt(t, done, bad)
}

// C20 拒绝跨账套、处理方、业务义务和输入的伪匹配。
func TestReceiptScope(t *testing.T) {
	e := checking(t)
	// 逐项破坏匹配条件。
	for _, mutate := range []func(*Receipt){
		func(r *Receipt) { r.Identity.TenantID++ }, func(r *Receipt) { r.Identity.BookID++ },
		func(r *Receipt) { r.Identity.InstructionKey = "other" }, func(r *Receipt) { r.Identity.HandlerCode = "other" },
		func(r *Receipt) { r.Identity.EffectKey = "other" }, func(r *Receipt) { r.Identity.InputDigest = strings.Repeat("2", 64) },
		func(r *Receipt) { r.ReceiptKey = "" }, func(r *Receipt) { r.ResultRef = "" },
	} {
		// 每次破坏一个条件，其余均匹配。
		r := receipt(e, "APPLIED")
		mutate(&r)
		rejectReceipt(t, e, r)
	}
}

// C19 旧失败回执不能把后一次尝试拉回受阻。
func TestReceiptLateFailure(t *testing.T) {
	e := checking(t)
	uncertain := receipt(e, "NOT_APPLIED")
	uncertain.Sealed = false
	rejectReceipt(t, e, uncertain)
	// 只有明确本次尝试已不能生效才允许恢复。
	proof := receipt(e, "NOT_APPLIED")
	stopped := confirm(t, e, proof, "BLOCKED")
	e = execute(t, stopped, command(stopped, "RESTORE"), "READY")
	e = execute(t, e, command(e, "DISPATCH"), "CHECKING")
	// 恢复沿用原指令号并产生下一尝试。
	if e.AttemptNo != 2 {
		t.Fatal("重试应推进尝试号")
	}
	rejectReceipt(t, e, proof)
	confirm(t, e, receipt(e, "APPLIED"), "APPLIED")
}

// stopCommand 保存永久失权的权威依据与处置原因。
func stopCommand(e Execution) Command {
	c := command(e, "TERMINATE")
	c.Permanent, c.Reason, c.CommandID, c.EvidenceRef = true, "永久失权", 45, "authorization-proof"
	return c
}

// C19 封止先登记意图，封止核对不能并发恢复。
func TestExecutionTermination(t *testing.T) {
	e := checking(t)
	stopped := confirm(t, e, receipt(e, "NOT_APPLIED"), "BLOCKED")
	stop := stopCommand(stopped)
	held := execute(t, stopped, stop, "BLOCKED")
	// 两阶段封止必须保留意图。
	if held.TerminateCommandID != stop.CommandID {
		t.Fatal("未记终止意图")
	}
	rejectExecution(t, held, command(held, "RESTORE"), ErrState)
	// 先成功恢复时旧终止请求不能再写入。
	live := execute(t, stopped, command(stopped, "RESTORE"), "READY")
	rejectExecution(t, live, stop, ErrConflict)
	done := confirm(t, held, receipt(held, "TERMINATED"), "TERMINATED")
	rejectExecution(t, done, command(done, "RESTORE"), ErrState)
	// 封止核对发现权威成功，旧单据只能补成功结果。
	confirm(t, held, receipt(held, "APPLIED"), "APPLIED")
}

// 未发送的指令可在一次事务内直接封止，不能无理由终止。
func TestExecutionNeverSent(t *testing.T) {
	e := ready()
	c := command(e, "DISPATCH")
	c.Eligible = false
	e = execute(t, e, c, "BLOCKED")
	stop := stopCommand(e)
	stop.Permanent = false
	rejectExecution(t, e, stop, ErrForbidden)
	stop.Permanent, stop.Reason = true, "  "
	rejectExecution(t, e, stop, ErrInvalid)
	execute(t, e, stopCommand(e), "TERMINATED")
}
