// 人事入职执行回执只核对原指令，未知结果和重放均不得产生新业务动作。
package per

import (
	"bytes"
	"encoding/gob"
	"strings"
	"testing"
	"time"

	"go-wind-admin/app/admin/service/internal/flow"
)

// readyEntry 构造符合公共执行契约的入职指令。
func readyEntry() flow.Execution {
	identity := flow.Effect{TenantID: 1, BookID: 2, InstructionKey: "per-entry-original", HandlerCode: "PER_ENTRY",
		EffectKey: "entry-effect", InputDigest: strings.Repeat("a", 64)}
	return flow.Execution{Identity: identity, State: "READY", Version: 1, InitiatorKey: "originator",
		DueAt: time.Unix(1700000000, 0).UTC()}
}

// checkingEntry 通过公共状态机登记一次真实尝试。
func checkingEntry(t *testing.T) flow.Execution {
	t.Helper()
	e := readyEntry()
	command := flow.Command{Action: "DISPATCH", ExpectedVersion: e.Version, At: e.DueAt,
		Authorized: true, InitiatorKey: e.InitiatorKey, Eligible: true}
	next, err := flow.Execute(e, command)
	if err != nil || next.State != "CHECKING" || next.AttemptNo != 1 {
		t.Fatalf("登记入职尝试失败：%#v，%v", next, err)
	}
	return next
}

// entryReceipt 返回关联原指令和当前尝试的权威回执。
func entryReceipt(e flow.Execution, outcome string) flow.Receipt {
	return flow.Receipt{Identity: e.Identity, AttemptNo: e.AttemptNo, Outcome: outcome,
		ReceiptKey: "receipt-1", ResultRef: "fact-1", EvidenceRef: "seal-proof", Sealed: true}
}

// sealingEntry 通过公共状态机登记已投递指令的终止意图。
func sealingEntry(t *testing.T) flow.Execution {
	t.Helper()
	e := checkingEntry(t)
	blocked, err := flow.ApplyReceipt(e, entryReceipt(e, "NOT_APPLIED"))
	if err != nil {
		t.Fatal("登记未生效证明失败：", err)
	}
	// 终止依据与原尝试使用不同的命令号。
	command := flow.Command{Action: "TERMINATE", ExpectedVersion: blocked.Version, At: blocked.DueAt,
		Authorized: true, InitiatorKey: blocked.InitiatorKey, Permanent: true, CommandID: 91,
		Reason: "永久失权", EvidenceRef: "termination-intent"}
	held, err := flow.Execute(blocked, command)
	if err != nil || held.TerminateCommandID != command.CommandID {
		t.Fatalf("登记终止意图失败：%#v，%v", held, err)
	}
	return held
}

// requireEntryResult 核对成功回执的完整副作用信号。
func requireEntryResult(t *testing.T, got EntryResult, err error, want EntryResult) {
	t.Helper()
	if err != nil || got != want {
		t.Fatalf("回执结果不符：got=%#v, err=%v, want=%#v", got, err, want)
	}
}

// requireEntryError 核对失败时原执行状态完整保留且没有释放信号。
func requireEntryError(t *testing.T, got EntryResult, err, want error, original flow.Execution) {
	t.Helper()
	if err != want || got != (EntryResult{Next: original}) {
		t.Fatalf("失败结果不符：got=%#v, err=%v, wantErr=%v", got, err, want)
	}
}

// TestPERExecutionReceiptDisconnectUnknown 断连后只查原号，未知结果不变更也不释放。
func TestPERExecutionReceiptDisconnectUnknown(t *testing.T) {
	e := checkingEntry(t)
	got, err := ReconcileEntry(e, entryReceipt(e, "UNKNOWN"))
	requireEntryResult(t, got, err, EntryResult{Next: e})
	effect, attempt, err := EntryQuery(e)
	if err != nil || effect != e.Identity || attempt != e.AttemptNo {
		t.Fatalf("未知结果未按原号查询：%#v, %d, %v", effect, attempt, err)
	}
}

// TestPERExecutionReceiptRestartQueriesOriginal 重启装载后仍查询原指令号和原尝试。
func TestPERExecutionReceiptRestartQueriesOriginal(t *testing.T) {
	e := checkingEntry(t)
	var buf bytes.Buffer
	if err := gob.NewEncoder(&buf).Encode(e); err != nil {
		t.Fatal("模拟重启保存失败：", err)
	}
	// 从序列化结果重新读取，不沿用原对象。
	var loaded flow.Execution
	if err := gob.NewDecoder(&buf).Decode(&loaded); err != nil {
		t.Fatal("模拟重启装载失败：", err)
	}
	effect, attempt, err := EntryQuery(loaded)
	if err != nil || effect != e.Identity || attempt != e.AttemptNo {
		t.Fatalf("重启后查询标识变化：%#v, %d, %v", effect, attempt, err)
	}
}

// TestPERExecutionReceiptRejectsOldAttempt 旧尝试回执不得覆盖当前尝试。
func TestPERExecutionReceiptRejectsOldAttempt(t *testing.T) {
	e := checkingEntry(t)
	receipt := entryReceipt(e, "APPLIED")
	receipt.AttemptNo--
	got, err := ReconcileEntry(e, receipt)
	requireEntryError(t, got, err, flow.ErrConflict, e)
	_, attempt, queryErr := EntryQuery(e)
	if queryErr != nil || attempt != e.AttemptNo {
		t.Fatal("旧回执改变了后续查询尝试")
	}
}

// TestPERExecutionReceiptRejectsOtherHandler 非入职指令及跨处理方回执均被拒绝。
func TestPERExecutionReceiptRejectsOtherHandler(t *testing.T) {
	e := checkingEntry(t)
	other := e
	other.Identity.HandlerCode = "OTHER"
	got, err := ReconcileEntry(other, entryReceipt(other, "APPLIED"))
	requireEntryError(t, got, err, flow.ErrInvalid, other)
	receipt := entryReceipt(e, "APPLIED")
	// 仅回执的处理方不同也必须拒绝。
	receipt.Identity.HandlerCode = "OTHER"
	got, err = ReconcileEntry(e, receipt)
	requireEntryError(t, got, err, flow.ErrConflict, e)
	if _, _, err = EntryQuery(other); err != flow.ErrInvalid {
		t.Fatal("其他处理方进入了入职查询")
	}
}

// TestPERExecutionReceiptRejectsIncompleteSeal 封止标志和权威证据缺一不可。
func TestPERExecutionReceiptRejectsIncompleteSeal(t *testing.T) {
	e := sealingEntry(t)
	for _, mutate := range []func(*flow.Receipt){
		func(r *flow.Receipt) { r.Sealed = false },
		func(r *flow.Receipt) { r.EvidenceRef = "" },
	} {
		receipt := entryReceipt(e, "TERMINATED")
		mutate(&receipt)
		got, err := ReconcileEntry(e, receipt)
		requireEntryError(t, got, err, flow.ErrInvalid, e)
	}
}

// TestPERExecutionReceiptReleasesCompletedSeal 只有本次新转为终止才释放预占。
func TestPERExecutionReceiptReleasesCompletedSeal(t *testing.T) {
	e := sealingEntry(t)
	receipt := entryReceipt(e, "TERMINATED")
	got, err := ReconcileEntry(e, receipt)
	if err != nil || !got.Changed || !got.Release || got.Next.State != "TERMINATED" {
		t.Fatalf("完整封止未正确释放：%#v, %v", got, err)
	}
	replayed, err := ReconcileEntry(got.Next, receipt)
	requireEntryError(t, replayed, err, flow.ErrState, got.Next)
}

// TestPERExecutionReceiptAcceptsSuccessWhileSealing 封止期间权威成功按已生效处理且不释放。
func TestPERExecutionReceiptAcceptsSuccessWhileSealing(t *testing.T) {
	e := sealingEntry(t)
	got, err := ReconcileEntry(e, entryReceipt(e, "APPLIED"))
	if err != nil || !got.Changed || got.Release || got.Next.State != "APPLIED" {
		t.Fatalf("封止期间权威成功被误处理：%#v, %v", got, err)
	}
	if _, _, err = EntryQuery(got.Next); err != flow.ErrState {
		t.Fatal("已生效指令仍允许查询或重发")
	}
}

// TestPERExecutionReceiptSuccessReplayConflict 相同成功只读，冲突重放保留原事实。
func TestPERExecutionReceiptSuccessReplayConflict(t *testing.T) {
	e := checkingEntry(t)
	applied, err := ReconcileEntry(e, entryReceipt(e, "APPLIED"))
	if err != nil || applied.Next.State != "APPLIED" || applied.Release {
		t.Fatal("首次成功回执未生效")
	}
	same, err := ReconcileEntry(applied.Next, entryReceipt(applied.Next, "APPLIED"))
	requireEntryResult(t, same, err, EntryResult{Next: applied.Next})
	conflict := entryReceipt(applied.Next, "APPLIED")
	conflict.ReceiptKey = "receipt-conflict"
	got, err := ReconcileEntry(applied.Next, conflict)
	requireEntryError(t, got, err, flow.ErrConflict, applied.Next)
}

// TestPERExecutionReceiptQueryRejectsResend 非待核状态不得借查询生成新投递。
func TestPERExecutionReceiptQueryRejectsResend(t *testing.T) {
	for _, state := range []string{"READY", "BLOCKED", "APPLIED", "TERMINATED"} {
		e := checkingEntry(t)
		e.State = state
		e.TerminateCommandID = 0
		effect, attempt, err := EntryQuery(e)
		if err != flow.ErrState || effect != (flow.Effect{}) || attempt != 0 {
			t.Fatal("非待核状态允许重发：", state)
		}
	}
}
