// 两份结果按本改期和原入职分别回查，只有落实的新日期可以产生下一代。
package service

import (
	"math"
	"testing"

	"github.com/stretchr/testify/require"
	"go-wind-admin/app/admin/service/internal/orgfacts"
)

// changeProgress 冻结实际查验后批准，尚未写入新日，两天新增仍占。
func changeProgress() ArrivalProgress {
	v, g, _ := actualChange()
	v.Change = "APPROVED"
	a := DateAmendment{Original: v.Key, Revision: 17, Day: v.Fact.Actual, Kind: "ACTUAL", Signed: v.Inspection}
	r := DateReceipt{Revision: 17, Execution: 21, Generation: 1, State: "READY"}
	held := []orgfacts.Period{{From: a.Day, Until: a.Original.Day}}
	return ArrivalProgress{Current: v, Change: a, Receipt: r, Instruction: DateInstruction{Execution: 21, Generation: 1}, HoldsChecked: true, ExtraHeld: held, Signer: g}
}

// appliedChange 已有改期成功回执和新代，尚未尝试原入职执行。
func appliedChange() ArrivalProgress {
	p := changeProgress()
	p.Current.Change = "NONE"
	p.Current.Key.Generation++
	p.Current.Key.Day = p.Change.Day
	p.Current.Review.Stage = "PROCESSING"
	p.Receipt.State, p.Receipt.Proof = "APPLIED", 37
	p.Receipt.Written = p.Current.Key
	return p
}

// TestPER0041Order 先按改期原指令回查，再查原入职。任一步不明不释放、不切代。
func TestPER0041Order(t *testing.T) {
	p := changeProgress()
	p.Receipt.State, p.Current.Execution = "CHECKING", "UNKNOWN"
	got := p.Decide()
	require.Equal(t, "QUERY_CHANGE", got.Action)
	require.Equal(t, int64(21), got.Execution)
	require.Equal(t, int64(1), got.Generation)
	require.Empty(t, got.ReturnExtra)
	// 新日已落实时只回查新一代入职指令。
	p = appliedChange()
	p.Current.Execution = "CHECKING"
	got = p.Decide()
	require.Equal(t, "QUERY_ENTRY", got.Action)
	require.Equal(t, p.Current.Key.Execution, got.Execution)
	require.Equal(t, int64(2), got.Generation)
	require.Empty(t, got.ReturnExtra)
}

// TestPER0041BeforeWrite 未写入新日的失败只能核本改期，未封止不得退新增。
func TestPER0041BeforeWrite(t *testing.T) {
	p := changeProgress()
	require.Equal(t, "APPLY_CHANGE", p.Decide().Action)
	p.Receipt.State, p.Receipt.Proof = "BLOCKED", 71
	got := p.Decide()
	require.Equal(t, "BLOCKED_CHANGE", got.Action)
	require.Empty(t, got.ReturnExtra)
	require.Equal(t, p.Change.Original, got.Effective)
	p.Receipt.State = "TERMINATED"
	require.Equal(t, "WAIT", p.Decide().Action)
	// 已有独立核实终止和封止记录，原入职仍有未知结果时继续等。
	p.Receipt.Decision = 72
	p.Current.Execution = "CHECKING"
	require.Equal(t, "QUERY_ENTRY", p.Decide().Action)
	require.Empty(t, p.Decide().ReturnExtra)
	p.Current.Execution = "READY"
	require.Equal(t, "REINSPECT", p.Decide().Action)
}

// TestPER0041Return 退回、撤回、无人终止审批及独立终止改期只退未退新增日。
func TestPER0041Return(t *testing.T) {
	for _, state := range []string{"RETURNED", "WITHDRAWN", "APPROVAL_TERMINATED", "TERMINATED"} {
		p := changeProgress()
		p.Receipt.State, p.Receipt.Proof, p.Receipt.Decision = state, 45, 46
		if state != "TERMINATED" {
			p.Current.Change = "NONE"
			p.Receipt.Execution, p.Receipt.Generation = 0, 0
			p.Instruction = DateInstruction{}
		}
		got := p.Decide()
		require.Equal(t, "REINSPECT", got.Action)
		require.Equal(t, p.Change.Original, got.Effective)
		require.Equal(t, []orgfacts.Period{{From: p.Change.Day, Until: p.Change.Original.Day}}, got.ReturnExtra)
		require.True(t, got.Invalidate)
		// 连点或已退不重退。
		p.ExtraHeld = nil
		require.Empty(t, p.Decide().ReturnExtra)
		require.Equal(t, "PRESENT", p.Current.Fact.State)
	}
}

// TestPER0041Applied 已亲验不再确认，原入职受阻按新日继续，永久失去资格另核整单。
func TestPER0041Applied(t *testing.T) {
	p := appliedChange()
	got := p.Decide()
	require.Equal(t, "AUTO_ENTRY", got.Action)
	require.Equal(t, p.Current.Key, got.Effective)
	p.Current.Execution, p.EntryProof = "BLOCKED", 90
	got = p.Decide()
	require.Equal(t, "BLOCKED_ENTRY", got.Action)
	require.Equal(t, p.Current.Key, got.Effective)
	require.Empty(t, got.ReturnExtra)
	// 只有恢复当前原指令才可继续，结果已成只回读。
	p.Current.Execution = "READY"
	require.Equal(t, "AUTO_ENTRY", p.Decide().Action)
	p.Current.Execution = "APPLIED"
	require.Equal(t, "REPLAY", p.Decide().Action)
	require.Empty(t, p.Decide().ReturnExtra)
}

// TestPER0041Frozen 冻结后原实际人换绑、失权、查验版或本人状态变化都不能自动办理。
func TestPER0041Frozen(t *testing.T) {
	for _, edit := range []func(*ArrivalProgress){
		func(p *ArrivalProgress) { p.Signer.Actor.Arrival = false }, func(p *ArrivalProgress) { p.Signer.Actor.Binding++ },
		func(p *ArrivalProgress) { p.Signer.Actor.Authority = "other" }, func(p *ArrivalProgress) { p.Signer.Actor = arrivalActor() },
		func(p *ArrivalProgress) { p.Current.Inspection.ID++ }, func(p *ArrivalProgress) { p.Current.Fact.Edition++ },
		func(p *ArrivalProgress) { p.Current.Review.Answer.State = "CHECK" }, func(p *ArrivalProgress) { p.Current.Approved = false },
		func(p *ArrivalProgress) { p.Current.Review.Stage = "CANCELLED" }, func(p *ArrivalProgress) { p.Change.Signed = ArrivalInspection{} },
	} {
		p := appliedChange()
		edit(&p)
		// 身份复核不通过不能顺带失效证据或释放名额。
		got := p.Decide()
		require.NotEqual(t, "AUTO_ENTRY", got.Action)
		require.Empty(t, got.ReturnExtra)
		require.False(t, got.Invalidate)
	}
}

// TestPER0041UnknownWrite 新日可能已写入但回执尚未核清时，仍要先查改期指令。
func TestPER0041UnknownWrite(t *testing.T) {
	p := appliedChange()
	p.Receipt.State, p.Receipt.Written, p.Receipt.Proof = "UNKNOWN", ArrivalKey{}, 0
	p.Current.Change, p.Current.Execution = "UNKNOWN", "UNKNOWN"
	got := p.Decide()
	require.Equal(t, "QUERY_CHANGE", got.Action)
	require.Equal(t, p.Instruction.Execution, got.Execution)
	require.Empty(t, got.ReturnExtra)
	p.Current.Key.Generation++
	require.Equal(t, "STALE", p.Decide().Action)
}

// TestPER0041Overflow 当前代次已经封顶时不得写出回绕的新代。
func TestPER0041Overflow(t *testing.T) {
	p := changeProgress()
	p.Current.Key.Generation = math.MaxInt64
	p.Change.Original = p.Current.Key
	p.Change.Signed.Key = p.Current.Key
	p.Current.Inspection = p.Change.Signed
	require.Equal(t, "STALE", p.Decide().Action)
}

// TestPER0041Concurrent 换到其他在办改期、原单已确认或已有终态，旧处置均不可推进。
func TestPER0041Concurrent(t *testing.T) {
	p := changeProgress()
	p.Current.Review.Stage = "CANCELLED"
	require.NotEqual(t, "APPLY_CHANGE", p.Decide().Action)
	p = changeProgress()
	p.Current.Saved = &ArrivalConfirmation{ID: 1}
	require.NotEqual(t, "APPLY_CHANGE", p.Decide().Action)
	// 旧改期终止的响应不得退新一次改期的增量。
	p = changeProgress()
	p.Receipt.State, p.Receipt.Proof, p.Receipt.Decision = "TERMINATED", 84, 85
	p.Current.Change = "APPROVING"
	require.Empty(t, p.Decide().ReturnExtra)
	p = plannedResult()
	p.Current.Review.Stage = "CANCELLED"
	require.NotEqual(t, "PENDING_ARRIVAL", p.Decide().Action)
}

// TestPER0041PlanArrival 计划批准遇员工到店不能当作已亲验，仍需查验。
func TestPER0041PlanArrival(t *testing.T) {
	p := appliedChange()
	p.Change.Kind, p.Change.Signed = "PLAN", ArrivalInspection{}
	p.Current.Inspection = ArrivalInspection{}
	p.Current.Review.Stage = "PENDING_ARRIVAL"
	require.Equal(t, "REINSPECT", p.Decide().Action)
	p.Current.Fact = ArrivalFact{State: "ABSENT"}
	got := p.Decide()
	require.Equal(t, "PENDING_ARRIVAL", got.Action)
	require.Equal(t, p.Current.Key, got.Effective)
	require.Empty(t, got.ReturnExtra)
}

// TestPER0041Latest 连续改期只认最后写入的代次，原执行不换号，旧回执不能推进新单。
func TestPER0041Latest(t *testing.T) {
	first := plannedResult()
	second := first
	second.Change = DateAmendment{Original: first.Current.Key, Revision: 27, Day: "2028-02-27", Kind: "PLAN"}
	second.Current.Key.Generation++
	second.Current.Key.Day = second.Change.Day
	second.Current.Fact, second.Current.Inspection = ArrivalFact{State: "ABSENT"}, ArrivalInspection{}
	second.Current.Review.Stage = "PENDING_ARRIVAL"
	second.Receipt = DateReceipt{Revision: 27, Execution: 22, Generation: 1, State: "APPLIED", Proof: 38, Written: second.Current.Key}
	second.Instruction = DateInstruction{Execution: 22, Generation: 1}
	got := second.Decide()
	require.Equal(t, "PENDING_ARRIVAL", got.Action)
	require.Equal(t, int64(3), got.Effective.Generation)
	require.Equal(t, first.Current.Key.Execution, got.Effective.Execution)
	// 后一次写成后只读新代。
	first.Current = second.Current
	require.Equal(t, "STALE", first.Decide().Action)
	second.Receipt = first.Receipt
	require.Equal(t, "STALE", second.Decide().Action)
}

// plannedResult 第一份计划已落实，员工还没来。
func plannedResult() ArrivalProgress {
	p := appliedChange()
	p.Change.Kind, p.Change.Signed = "PLAN", ArrivalInspection{}
	p.Current.Fact, p.Current.Inspection = ArrivalFact{State: "ABSENT"}, ArrivalInspection{}
	p.Current.Review.Stage = "PENDING_ARRIVAL"
	return p
}

// TestPER0041WrongReceipt 关联单、生效回执、日期和代次必须逐项对应。
func TestPER0041WrongReceipt(t *testing.T) {
	for _, edit := range []func(*ArrivalProgress){
		func(p *ArrivalProgress) { p.Receipt.Proof = 0 }, func(p *ArrivalProgress) { p.Receipt.Revision++ }, func(p *ArrivalProgress) { p.Receipt.Execution = p.Current.Key.Execution },
		func(p *ArrivalProgress) { p.Receipt.Written.Case++ }, func(p *ArrivalProgress) { p.Receipt.Written.Generation++ }, func(p *ArrivalProgress) { p.Receipt.Written.Day = p.Change.Original.Day },
		func(p *ArrivalProgress) { p.Current.Key.Execution++ }, func(p *ArrivalProgress) { p.Current.Key.Scope.Book++ }, func(p *ArrivalProgress) { p.Current.Key.Generation++ },
		func(p *ArrivalProgress) { p.Receipt.Execution++ }, func(p *ArrivalProgress) { p.Receipt.Generation++ }, func(p *ArrivalProgress) { p.Instruction = DateInstruction{} },
	} {
		p := appliedChange()
		edit(&p)
		got := p.Decide()
		require.NotEqual(t, "AUTO_ENTRY", got.Action)
		require.Empty(t, got.ReturnExtra)
	}
}
