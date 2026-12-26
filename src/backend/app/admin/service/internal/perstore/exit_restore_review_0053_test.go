// 只查当次核准的可用依据，不把恢复主岗当成重新授予权限或开放历史材料。
package perstore

import (
	"testing"
	"time"

	"go-wind-admin/app/admin/service/internal/flow"
	"go-wind-admin/app/admin/service/internal/orgfacts"
)

// stage0053 送审和批准时尚无已批执行，续办先通过既有受阻恢复，再查执行条件。
func stage0053(stage string) (exitCorrection, exitRestoreView) {
	q, v := restore0053("2026-12-31")
	v.stage = stage
	if stage == "SUBMIT" || stage == "APPROVE" {
		v.execution = flow.Execution{}
	}
	return q, v
}

// TestPER0053Conflicts 各阶段都查全部在办，新增主岗和确认前保留期间须全覆盖。
func TestPER0053Conflicts(t *testing.T) {
	for _, stage := range []string{"SUBMIT", "APPROVE", "EXECUTE", "RESUME"} {
		t.Run(stage, func(t *testing.T) {
			q, v := stage0053(stage)
			if stage == "SUBMIT" || stage == "APPROVE" {
				expect0053(t, q, v, stage)
			} else {
				apply0053(t, q, v)
			}
			// 冲突先于送审或批准则拒绝，已批后不倒退原批准。
			want := "REJECT"
			if v.execution.State == "READY" {
				want = "WAIT"
			}
			for _, reason := range []string{"REHIRED", "REHIRE_PENDING", "MERGE", "SPLIT", "TRANSFER", "ROSTER_IMPORT", "CHANGE", "CORRECTION"} {
				v.conflict = reason
				expect0053(t, q, v, want)
			}
			v.conflict = ""
			checkScope0053(t, q, v, want)
		})
	}
}

// checkScope0053 锁期只在中间一天或确认前的未来保留量不足，均不可恢复。
func checkScope0053(t *testing.T, q exitCorrection, v exitRestoreView, want string) {
	t.Helper()
	v.dates.Locked = []orgfacts.Period{{From: "2026-12-21", Until: "2026-12-22"}}
	expect0053(t, q, v, want)
	v.dates.Locked = nil
	// 首日不足和跨过新日的保留额不足分别判断。
	for _, period := range []orgfacts.Period{{}, {From: "2026-12-21"}, {From: "2026-12-20", Until: "2027-01-01"}} {
		v.capacity = period
		expect0053(t, q, v, want)
	}
}

// TestPER0053OnlyHistoryScope 仅补历史也要核清每一天的占用，但不重开本人或他司入口。
func TestPER0053OnlyHistoryScope(t *testing.T) {
	q, v := restore0053("2026-12-21")
	v.impactsEntry, v.otherEntry = true, "SUBMITTED"
	v.capacity.From = "2026-12-21"
	expect0053(t, q, v, "WAIT")
	v.capacity.From = "2026-12-20"
	v.sealed, v.otherCardReview = true, true
	got := apply0053(t, q, v)
	if got.use != (exitRestoreUse{}) {
		t.Fatal("补历史影响现用入口或卡")
	}
}

// TestPER0053OtherEntry 只让影响依据的已送审入职优先，他司尚未提交则跟随恢复结果重认。
func TestPER0053OtherEntry(t *testing.T) {
	for _, stage := range []string{"SUBMIT", "APPROVE", "EXECUTE", "RESUME"} {
		q, v := stage0053(stage)
		want := "REJECT"
		if v.execution.State == "READY" {
			want = "WAIT"
		}
		// 他司审批、已批、待核和受阻都不能改其依据。
		v.impactsEntry = true
		for _, state := range []string{"SUBMITTED", "BLOCKED", "APPROVED", "RESCHEDULE", "CHECKING", "UNKNOWN"} {
			v.otherEntry = state
			expect0053(t, q, v, want)
		}
		if v.execution.State == "" {
			continue
		}
		checkOtherEntry0053(t, q, v)
	}
}

// checkOtherEntry0053 他司入职不依赖本次改动时不阻塞，未送审的受影响入职须重认。
func checkOtherEntry0053(t *testing.T, q exitCorrection, v exitRestoreView) {
	t.Helper()
	v.impactsEntry = false
	apply0053(t, q, v)
	v.impactsEntry = true
	for _, state := range []string{"DRAFT", "RETURNED", "WITHDRAWN", "APPLIED"} {
		v.otherEntry = state
		got := apply0053(t, q, v)
		if got.use.recheckEntry != (state == "DRAFT" || state == "RETURNED") {
			t.Fatalf("他司入职 %s 重认错误", state)
		}
	}
}

// TestPER0053CardOrder 他司先换卡只能沿用现卡。本次先恢复时，使覆盖范围已改变的旧核查失效。
func TestPER0053CardOrder(t *testing.T) {
	q, v := stage0053("APPROVE")
	v.basis.card = "乙新卡"
	expect0053(t, q, v, "RECHECK")
	q.basis = v.basis
	expect0053(t, q, v, "APPROVE")
	// 补记已核查的同一新卡后，资料用途只从实际办理时开始。
	_, current := stage0053("EXECUTE")
	current.basis, current.otherCardReview = v.basis, true
	got := apply0053(t, q, current)
	if got.use.card != "乙新卡" || !got.use.from.Equal(current.at) || !got.use.invalidateReview {
		t.Fatalf("错误沿用历史卡或倒填现卡用途 %+v", got.use)
	}
	// 已经批准后再变动，旧依据不可沿用时仅能核实本次终止条件。
	current.basis.card = "乙再次换卡"
	expect0053(t, q, current, "VERIFY_TERMINATION")
}

// TestPER0053DayRecheck 审批前跨日要在原单追加核查。内容变化须退回，不能在原批准上改范围。
func TestPER0053DayRecheck(t *testing.T) {
	q, v := stage0053("APPROVE")
	v.at, v.basis.day = day0053(24), "2026-12-24"
	expect0053(t, q, v, "RECHECK")
	q.basis.day = v.basis.day
	expect0053(t, q, v, "APPROVE")
	v.basis.scope = "甲乙丙"
	expect0053(t, q, v, "RECHECK")
	v.changed = true
	expect0053(t, q, v, "RETURN")
	// 旧批准从未核过恢复时，不得借本次经办重验直接放行。
	q, v = stage0053("EXECUTE")
	q.basis.includesRecovery = false
	expect0053(t, q, v, "VERIFY_TERMINATION")
	v.basis.day = "2026-12-22"
	expect0053(t, q, v, "REJECT")
}

// TestPER0053BothRights 新待离职提交及批准的两类资格各自独立，不能通过换绑或代理回避。
func TestPER0053BothRights(t *testing.T) {
	for _, stage := range []string{"SUBMIT", "APPROVE"} {
		q, v := stage0053(stage)
		v.submitter.exit = false
		expect0053(t, q, v, "REJECT")
		v.submitter.exit, v.submitter.party.authorized = true, false
		expect0053(t, q, v, "REJECT")
	}
	// 批准时重审本人、历次提出人、经办、自然人根及其委托来源。
	for _, person := range []string{"staff", "甲", "乙", "旧经办", "旧号"} {
		q, v := stage0053("APPROVE")
		q.approver.actor.PersonKey = person
		v.approver.party = q.approver
		expect0053(t, q, v, "REJECT")
		q, v = stage0053("APPROVE")
		q.approver.principal = person
		v.approver.party = q.approver
		expect0053(t, q, v, "REJECT")
	}
}

// TestPER0053ApprovalLost 失权前不能审批。批准后必须等原人原绑定，不能直接换人或沿用旧权限。
func TestPER0053ApprovalLost(t *testing.T) {
	q, v := stage0053("APPROVE")
	v.approver.exit = false
	expect0053(t, q, v, "REJECT")
	v.approver.exit, v.approver.party.authorized = true, false
	expect0053(t, q, v, "REJECT")
	for _, stage := range []string{"EXECUTE", "RESUME"} {
		q, v = stage0053(stage)
		// 续办只等原人原绑定，不得换办。
		v.approver.state = "TEMPORARY_LOSS"
		expect0053(t, q, v, "WAIT")
		v.approver.state = "ACTIVE"
		v.approver.party.actor.BindingID++
		expect0053(t, q, v, "WAIT")
		v.approver.party = party0054(8, "另一个人")
		expect0053(t, q, v, "WAIT")
		v.approver.party = q.approver
		apply0053(t, q, v)
		v.submitter.exit = false
		expect0053(t, q, v, "WAIT")
	}
}

// TestPER0053CrossDayLoss 新末日也已过仍复核原资格，永久失权不能凭状态直接终止。
func TestPER0053CrossDayLoss(t *testing.T) {
	q, v := restore0053("2026-12-24")
	v.at, v.basis.day, v.capacity.Until = day0053(25), "2026-12-25", "2026-12-25"
	v.basis.includesRecovery = false
	// 即使只补历史，仍须同时核两方。
	for _, who := range []*exitRestoreRight{&v.submitter, &v.approver} {
		who.state = "TEMPORARY_LOSS"
		expect0053(t, q, v, "WAIT")
		who.state = "PERMANENT_LOSS"
		expect0053(t, q, v, "VERIFY_TERMINATION")
		who.state = "ACTIVE"
	}
	got := apply0053(t, q, v)
	if got.mode != "HISTORY" || got.pending != nil {
		t.Fatal("跨日后错误重开现职")
	}
}

// TestPER0053UnknownAndReplay 原提交失联先回查两项，查明成功或已经终止均不再写入。
func TestPER0053UnknownAndReplay(t *testing.T) {
	q, v := restore0053("2026-12-31")
	v.approver.state = "PERMANENT_LOSS"
	for state, want := range map[string]string{"CHECKING": "CHECK", "APPLIED": "REPLAY", "TERMINATED": "REPLAY", "BLOCKED": "VERIFY_TERMINATION"} {
		v.execution.State = state
		expect0053(t, q, v, want)
	}
	// 即使旧页命中成功回执也不能跨原执行。
	v.execution.State, v.execution.Identity.InstructionKey = "APPLIED", "other"
	expect0053(t, q, v, "REJECT")
}

// TestPER0053RecheckOrder 他司先送审后即使需重查现卡也应等入职办完，再按最新事实作结论。
func TestPER0053RecheckOrder(t *testing.T) {
	q, v := stage0053("EXECUTE")
	v.otherEntry, v.impactsEntry, v.basis.scope = "APPROVED", true, "甲乙丙"
	expect0053(t, q, v, "WAIT")
	v.otherEntry = "APPLIED"
	expect0053(t, q, v, "VERIFY_TERMINATION")
	// 提交时不得承接过期的资料范围。
	q, v = stage0053("SUBMIT")
	v.basis.materials = "资料二"
	expect0053(t, q, v, "RECHECK")
}

// TestPER0053ExecutionGuard 执行重查原指令、实际期间和封止意图，不能仅凭待执行状态写入。
func TestPER0053ExecutionGuard(t *testing.T) {
	for name, edit := range map[string]func(*exitRestoreView){
		"终止在途":   func(v *exitRestoreView) { v.execution.TerminateCommandID = 12 },
		"未到约定时间": func(v *exitRestoreView) { v.execution.DueAt = day0053(24) },
		"已查实成功":  func(v *exitRestoreView) { v.execution.ReceiptKey = "已收" },
		// 在此处核对来源和执行状态完整性。
		"缺执行版本": func(v *exitRestoreView) { v.execution.Version = 0 },
		"失效主岗":  func(v *exitRestoreView) { v.primary.Period.From = "2026-12-20" },
	} {
		t.Run(name, func(t *testing.T) {
			q, v := stage0053("EXECUTE")
			edit(&v)
			expect0053(t, q, v, "REJECT")
		})
	}
}

// TestPER0053ConfirmNewOnly 新单直接交给当前确认判定，首位离职经办和恢复批准人不再承担提交责任。
func TestPER0053ConfirmNewOnly(t *testing.T) {
	q, v := restore0053("2026-12-31")
	pending := apply0053(t, q, v).pending
	if pending == nil {
		t.Fatal("没有新确认安排")
	}
	d := duty0054()
	d.current = pending.source
	actor := party0054(4, "确认人")
	if !d.canConfirm(pending.source, actor) || d.canConfirm(q.original.source, actor) {
		t.Fatal("只有乙提交的当前安排能在新截止后确认")
	}
	// 原甲的绑定、失权的乙均不可用丙或其他人代替。
	d.checkedBinding = q.original.source.submitter.BindingID
	if d.canConfirm(pending.source, actor) {
		t.Fatal("沿用首次离职提交人")
	}
	d.checkedBinding, d.entitlement = q.submitter.actor.BindingID, "TEMPORARY_LOSS"
	if d.canConfirm(pending.source, actor) {
		t.Fatal("绕过现行提交人资格")
	}
}

// TestPER0053LocalMidnight 上海零点一过，只补前一日结束的历史。原恢复身份和绑定仍须复验。
func TestPER0053LocalMidnight(t *testing.T) {
	q, v := restore0053("2026-12-23")
	v.at = day0053(24).Add(-10 * time.Hour)
	v.basis.day, v.basis.includesRecovery = "2026-12-24", false
	v.capacity.Until = "2026-12-24"
	if got := apply0053(t, q, v); got.mode != "HISTORY" || got.pending != nil {
		t.Fatal("当地跨日仍然恢复现值")
	}
	// 前一刻仍是新末日，在册至当天结束，并继续保留编制。
	v.at = v.at.Add(-time.Nanosecond)
	v.basis, v.capacity.Until = q.basis, ""
	if got := apply0053(t, q, v); got.mode != "PENDING" || got.pending == nil {
		t.Fatal("当地当日提前结束")
	}
}

// TestPER0053MissedRecovery 批准时本应核恢复而漏核，执行拖到新末日之后不能借历史路径绕过。
func TestPER0053MissedRecovery(t *testing.T) {
	q, v := restore0053("2026-12-21")
	q.basis.day = "2026-12-20"
	expect0053(t, q, v, "VERIFY_TERMINATION")
}

// TestPER0053NoEmptyRestore 原雇佣自然终点未晚于有效截止，不能制造空的主岗和编制期间。
func TestPER0053NoEmptyRestore(t *testing.T) {
	q, v := restore0053("")
	v.dates.Until, v.capacity.Until = "2026-12-20", "2026-12-20"
	expect0053(t, q, v, "WAIT")
}
