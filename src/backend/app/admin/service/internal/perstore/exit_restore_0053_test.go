// 从最新一次已确认离职出发，逐项核对历史、恢复和唯一新安排的边界。
package perstore

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"go-wind-admin/app/admin/service/internal/flow"
	"go-wind-admin/app/admin/service/internal/orgfacts"
)

// day0053 上海当地业务日十时，确认和恢复均按同一属地核算。
func day0053(day int) time.Time { return time.Date(2026, 12, day, 2, 0, 0, 0, time.UTC) }

// case0053 由服务端分别预分配原离职、更正和新离职的独立标识。
func case0053(id int64, key string) exitIssue {
	return exitIssue{caseID: id, revisionID: id + 10, executionID: id + 20, acceptance: "accept-" + key,
		effect: flow.Effect{TenantID: 1, BookID: 3, HandlerCode: "PER_TERM", InstructionKey: "instruction-" + key,
			EffectKey: "effect-" + key, InputDigest: strings.Repeat(key, 64)}}
}

// restore0053 十九日离职，二十日确认，乙提交更正，丙独立批准，二十三日办理。
func restore0053(last string) (exitCorrection, exitRestoreView) {
	s := duty0054().current
	old := case0053(31, "a")
	s.arrangement.LastDay, s.arrangement.State = "2026-12-19", "CONFIRMED"
	s.submitter, s.arrangement.SubmitBindingID, s.effect = party0054(1, "甲").actor, 11, old.effect
	source := exitConfirmed{source: s, issue: old, receipt: "confirmed-20"}
	b := exitRestoreBasis{day: "2026-12-23", scope: "甲乙", materials: "资料一", card: "乙现卡", includesRecovery: last == "" || last >= "2026-12-23"}
	q := exitCorrection{original: source, change: case0053(61, "b"), last: last, revoke: last == "", basis: b,
		submitter: party0054(2, "乙"), approver: party0054(3, "丙"), approvalRef: "approval-61",
		rule: flow.Basis{RuleID: 7, Steps: 1, Digest: strings.Repeat("b", 64), EffectiveAt: day0053(23)}}
	return q, view0053(q)
}

// view0053 实际办理时查到的现卡、工作、权限和编制，均与锁内核准事实相符。
func view0053(q exitCorrection) exitRestoreView {
	a := segment0051("主", "PRIMARY", "2026-12-20")
	v := exitRestoreView{current: q.original, at: day0053(23), stage: "EXECUTE", basis: q.basis,
		execution: flow.Execution{Identity: q.change.effect, State: "READY", InitiatorKey: "乙", Version: 2, DueAt: day0053(23)},
		submitter: exitRestoreRight{party: q.submitter, exit: true, state: "ACTIVE"},
		approver:  exitRestoreRight{party: q.approver, exit: true, state: "ACTIVE"},
		primary:   a, occupancy: "OCCUPIED", capacity: orgfacts.Period{From: "2026-12-20"},
		historyVerified: true, handlers: []string{"旧经办"}, aliases: map[string]string{"旧号": "旧经办"},
		fresh: case0053(91, "c")}
	v.dates.First = a.Period.From
	// 只补历史时仅对新增日期核实占用。
	if !q.basis.includesRecovery {
		v.capacity.Until = "2026-12-22"
	}
	return v
}

// apply0053 只接收可同事务一次写入的整组结果。
func apply0053(t *testing.T, q exitCorrection, v exitRestoreView) exitRestoreWrite {
	t.Helper()
	d := q.decide(v)
	if d.action != "APPLY" || d.write == nil || d.write.correction != q.change || d.write.state != "APPLIED" || d.write.original != q.original {
		t.Fatalf("未给出更正与恢复的完整依据 %+v", d)
	}
	return *d.write
}

// TestPER0053OnlyHistory 新末日已过，仅补二十、二十一日，清除从二十二日起算，无现卡用途。
func TestPER0053OnlyHistory(t *testing.T) {
	q, v := restore0053("2026-12-21")
	v.fresh = exitIssue{}
	v.submitter.exit, v.approver.exit = false, false
	got := apply0053(t, q, v)
	span := orgfacts.Period{From: "2026-12-20", Until: "2026-12-22"}
	if got.mode != "HISTORY" || got.primary != "主" || got.period != span || got.capacity != span || got.clearFrom != span.Until {
		t.Fatalf("补历史错误 %+v", got)
	}
	// 迟办的历史不得变成新的确认或资料授权。
	if got.pending != nil || got.use != (exitRestoreUse{}) {
		t.Fatalf("只补历史却恢复现值或产生新单 %+v", got)
	}
}

// TestPER0053RecoverTodayOrLater 以实际办理地的今天为界，补主岗到新末日，编制仍保留至新确认。
func TestPER0053RecoverTodayOrLater(t *testing.T) {
	for last, end := range map[string]string{"2026-12-23": "2026-12-24", "2026-12-31": "2027-01-01"} {
		q, v := restore0053(last)
		got := apply0053(t, q, v)
		span := orgfacts.Period{From: "2026-12-20", Until: end}
		if got.mode != "PENDING" || got.primary != "主" || got.period != span || got.capacity != v.capacity || got.clearFrom != "" || got.pending == nil {
			t.Fatalf("恢复未保持新增期间与保留额 %+v", got)
		}
		checkPending0053(t, q, v, *got.pending)
	}
}

// checkPending0053 新批准仅复用本次规则、责任人和批准依据，受理与指令均为新身份。
func checkPending0053(t *testing.T, q exitCorrection, v exitRestoreView, n exitPending) {
	t.Helper()
	s := n.source
	if n.issue != v.fresh || s.effect != n.issue.effect || s.arrangement.RevisionID != v.fresh.revisionID || s.arrangement.LastDay != q.last || !s.arrangement.Pending() {
		t.Fatalf("新修订没有独立执行身份 %+v", n)
	}
	if s.submitter != q.submitter.actor || s.arrangement.SubmitBindingID != 12 || n.approver != q.approver.actor || n.approvalRef != q.approvalRef {
		t.Fatal("错误沿用首次离职旧提交或审批身份")
	}
	checkExecution0053(t, q, v, n)
}

// checkExecution0053 新冻结修订已批准，没有二审任务，执行至新截止次日才可确认。
func checkExecution0053(t *testing.T, q exitCorrection, v exitRestoreView, n exitPending) {
	t.Helper()
	s := n.source
	if n.revision.State != "APPROVED" || n.revision.Assignee != (flow.Actor{}) || n.revision.Submitter != s.submitter || n.revision.Frozen.RuleID != q.rule.RuleID || n.revision.Frozen.Digest != v.fresh.effect.InputDigest {
		t.Fatalf("新修订缺少冻结内容或多出一次审批 %+v", n.revision)
	}
	// 截止时间取自新安排，不能沿用上次离职的执行身份。
	st, err := s.arrangement.At(v.at)
	if err != nil || n.execution.State != "READY" || n.execution.Identity != s.effect || !n.execution.DueAt.Equal(st.Cutoff) || n.execution.InitiatorKey != "乙" {
		t.Fatal("新执行没有绑定新截止或本次提交人")
	}
}

// TestPER0053RevokeOnlyPrimary 撤销后连续在职，原免占不凭空增额，已封闭材料只提示恢复后另补。
func TestPER0053RevokeOnlyPrimary(t *testing.T) {
	q, v := restore0053("")
	v.occupancy, v.capacity = "EXEMPT", orgfacts.Period{}
	q.basis.card, v.basis.card = "", ""
	v.sealed = true
	v.submitter.exit, v.approver.exit = false, false
	got := apply0053(t, q, v)
	if got.mode != "RESTORE" || got.pending != nil || got.primary != "主" || got.period != (orgfacts.Period{From: "2026-12-20"}) || got.capacity != (orgfacts.Period{}) {
		t.Fatalf("撤销未只恢复原主岗 %+v", got)
	}
	if !got.use.supplement || got.use.card != "" || got.clearFrom != "" || got.original.source.arrangement.State != "CONFIRMED" {
		t.Fatalf("错误重开旧件或覆盖原确认 %+v", got)
	}
}

// TestPER0053SingleApproval 已离职更正只能使用一步审批，零步或两步都不能直接生效。
func TestPER0053SingleApproval(t *testing.T) {
	for _, steps := range []int32{0, 2} {
		t.Run(fmt.Sprintf("steps=%d", steps), func(t *testing.T) {
			q, v := restore0053("2026-12-31")
			q.rule.Steps = steps
			expect0053(t, q, v, "REJECT")
		})
	}
}

// expect0053 所有非生效路径均不能附带主岗、编制、资料或待确认写入。
func expect0053(t *testing.T, q exitCorrection, v exitRestoreView, want string) {
	t.Helper()
	if d := q.decide(v); d.action != want || d.write != nil {
		t.Fatalf("期望 %s 且无恢复写入，实际 %+v", want, d)
	}
}

// TestPER0053InvalidSource 仅从最新确认延后或撤销，旧页和其他雇佣不能发起。
func TestPER0053InvalidSource(t *testing.T) {
	for name, edit := range map[string]func(*exitCorrection, *exitRestoreView){
		"未确认": func(q *exitCorrection, v *exitRestoreView) {
			q.original.source.arrangement.State = "PENDING"
			v.current = q.original
		},
		"已有新确认":  func(_ *exitCorrection, v *exitRestoreView) { v.current.receipt = "new" },
		"往前":     func(q *exitCorrection, _ *exitRestoreView) { q.last = "2026-12-18" },
		"同日":     func(q *exitCorrection, _ *exitRestoreView) { q.last = "2026-12-19" },
		"漏末日":    func(q *exitCorrection, _ *exitRestoreView) { q.last = "" },
		"撤销夹带日期": func(q *exitCorrection, _ *exitRestoreView) { q.revoke = true },
		// 不能借恢复主岗重建兼岗、支援或其他工作。
		"兼岗":   func(_ *exitCorrection, v *exitRestoreView) { v.primary.Kind = "PART_TIME" },
		"支援":   func(_ *exitCorrection, v *exitRestoreView) { v.primary.Kind = "SECONDMENT" },
		"其他工作": func(_ *exitCorrection, v *exitRestoreView) { v.primary.Employment = "job-2" },
		"非原末段": func(_ *exitCorrection, v *exitRestoreView) { v.primary.Period.Until = "2026-12-19" },
	} {
		t.Run(name, func(t *testing.T) { q, v := restore0053("2026-12-31"); edit(&q, &v); expect0053(t, q, v, "REJECT") })
	}
}

// TestPER0053AtomicIssue 任何新受理要素缺失或重复都会挡住整笔生效，不可先补主岗再补修订。
func TestPER0053AtomicIssue(t *testing.T) {
	for name, edit := range map[string]func(*exitIssue, exitCorrection){
		"无新受理": func(n *exitIssue, _ exitCorrection) { n.acceptance = "" },
		"原单号":  func(n *exitIssue, q exitCorrection) { n.caseID = q.original.issue.caseID },
		"更正受理": func(n *exitIssue, q exitCorrection) { n.acceptance = q.change.acceptance },
		// 新修订和执行身份与旧离职及本次更正分离。
		"原修订":   func(n *exitIssue, q exitCorrection) { n.revisionID = q.original.issue.revisionID },
		"更正执行":  func(n *exitIssue, q exitCorrection) { n.executionID = q.change.executionID },
		"沿用旧指令": func(n *exitIssue, q exitCorrection) { n.effect.InstructionKey = q.original.issue.effect.InstructionKey },
		"跨账套":   func(n *exitIssue, _ exitCorrection) { n.effect.BookID++ },
		"摘要缺失":  func(n *exitIssue, _ exitCorrection) { n.effect.InputDigest = "" },
	} {
		t.Run(name, func(t *testing.T) {
			q, v := restore0053("2026-12-31")
			edit(&v.fresh, q)
			expect0053(t, q, v, "REJECT")
		})
	}
}
