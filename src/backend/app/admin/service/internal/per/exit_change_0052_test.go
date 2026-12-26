// 待确认离职的关联申请只使用工作地日期、当前批准依据和本次提出人的独立资格。
package per

import (
	"testing"
	"time"

	"go-wind-admin/app/admin/service/internal/orgfacts"
)

// change0052 已于二十四日截止的原单，提出人和原提交人不同。
func change0052() ExitChangeRequest {
	return ExitChangeRequest{
		Source: ExitArrangement{ExitSchedule: schedule0050(), RevisionID: 61, CutoffEpoch: 3, SubmitBindingID: 11},
		Action: "RESCHEDULE", NewDay: "2026-12-31", Reason: "合成改期", BindingID: 22, Authorized: true,
		OriginalState: "READY", Dates: ExitDateBasis{First: "2026-01-01"},
	}
}

// tick0052 上海当地业务日开始的一瞬。
func tick0052(day int) time.Time {
	return time.Date(2026, 12, day-1, 16, 0, 0, 0, time.UTC)
}

// TestPER0052Deadline 截止当天可新提改期或取消，跨过工作地零点只处理已提交的申请。
func TestPER0052Deadline(t *testing.T) {
	q := change0052()
	for _, action := range []string{"RESCHEDULE", "CANCEL_EXIT"} {
		q.Action = action
		if action == "CANCEL_EXIT" {
			q.NewDay = ""
		}
		// 最后一刻仍允许提出，不能提前按 UTC 自然日判断。
		change, err := q.Submit(q.Source, tick0052(25).Add(-time.Nanosecond), ExitInterlock{})
		if err != nil || change.original != q.Source || change.submitBindingID != 22 || change.newDay != q.NewDay {
			t.Fatalf("截止当日提出 %s 失败 %v", action, err)
		}
		if _, err = q.Submit(q.Source, tick0052(25), ExitInterlock{}); err == nil {
			t.Fatal("截止次日仍能另提")
		}
	}
}

// TestPER0052ProposedDate 可以提前到今天，不能早于提交日、落在锁期或以改期名义取消。
func TestPER0052ProposedDate(t *testing.T) {
	q := change0052()
	q.NewDay = "2026-12-22"
	if _, err := q.Submit(q.Source, tick0052(22), ExitInterlock{}); err != nil {
		t.Fatal("不能提前至提交日")
	}
	// 以业务日而非经过的小时数判定，另查本次适用锁期。
	if _, err := q.Submit(q.Source, tick0052(23), ExitInterlock{}); err == nil {
		t.Fatal("可改至早于提交日")
	}
	q.Dates.Locked = []orgfacts.Period{{From: q.NewDay, Until: "2026-12-23"}}
	denySubmit0052(t, q)
	q.NewDay = ""
	denySubmit0052(t, q)
	q.Action, q.NewDay = "CANCEL_EXIT", "2026-12-22"
	denySubmit0052(t, q)
}

// denySubmit0052 拒绝不得生成任何可继续办理的关联申请。
func denySubmit0052(t *testing.T, q ExitChangeRequest) {
	t.Helper()
	if got, err := q.Submit(q.Source, tick0052(22), ExitInterlock{}); err == nil || got != (ExitChange{}) {
		t.Fatalf("应拒绝提出，实际 %+v，错误 %v", got, err)
	}
}

// TestPER0052Blocked 原经办受阻也可由其他合格人提，先查明未执行及所有旧尝试已关闭。
func TestPER0052Blocked(t *testing.T) {
	q := change0052()
	q.OriginalState = "BLOCKED"
	denySubmit0052(t, q)
	q.Unapplied = true
	denySubmit0052(t, q)
	q.AttemptsClosed = true
	// 原单无法恢复不妨碍另行重审取消。
	q.Action, q.NewDay = "CANCEL_EXIT", ""
	if _, err := q.Submit(q.Source, tick0052(24), ExitInterlock{}); err != nil {
		t.Fatal("合格 HR 不得提出取消", err)
	}
	q.Unapplied = false
	denySubmit0052(t, q)
}

// TestPER0052Conflicts 同一有效安排的其他处理中事项均与本次提交互斥。
func TestPER0052Conflicts(t *testing.T) {
	q := change0052()
	for _, busy := range []ExitInterlock{{Change: true}, {Replacement: true}, {Confirmation: true}, {Restore: true}, {Correction: true}, {Unknown: true}} {
		if _, err := q.Submit(q.Source, tick0052(22), busy); err == nil {
			t.Fatal("在途事项未拦截", busy)
		}
	}
	// 同日期改回也不能重用旧草稿，替代后的新提交人亦不能套用旧安排。
	for _, edit := range []func(*ExitArrangement){
		func(s *ExitArrangement) { s.LastDay = "2026-12-26" }, func(s *ExitArrangement) { s.CutoffEpoch++ },
		func(s *ExitArrangement) { s.RevisionID++ }, func(s *ExitArrangement) { s.SubmitBindingID++ },
	} {
		current := q.Source
		edit(&current)
		if _, err := q.Submit(current, tick0052(22), ExitInterlock{}); err == nil {
			t.Fatal("接受过期关联依据")
		}
	}
}

// TestPER0052Admission 未获权、旧执行待核、已确认或缺少明确改动内容均不得提出。
func TestPER0052Admission(t *testing.T) {
	for _, edit := range []func(*ExitChangeRequest){
		func(q *ExitChangeRequest) { q.Authorized = false }, func(q *ExitChangeRequest) { q.BindingID = 0 },
		func(q *ExitChangeRequest) { q.Reason = "  " }, func(q *ExitChangeRequest) { q.Action = "REPLACE" },
		func(q *ExitChangeRequest) { q.Source.State = "CONFIRMED" }, func(q *ExitChangeRequest) { q.OriginalState = "CHECKING" },
		func(q *ExitChangeRequest) { q.Source.CutoffEpoch = 0 }, func(q *ExitChangeRequest) { q.Source.SubmitBindingID = 0 },
		func(q *ExitChangeRequest) { q.Source.RevisionID = 0 }, func(q *ExitChangeRequest) { q.OriginalState = "APPLIED" },
	} {
		q := change0052()
		edit(&q)
		denySubmit0052(t, q)
	}
}

// pending0052 在原截止前提交，默认于二十七日取得权威进度。
func pending0052(t *testing.T, last string) (ExitChange, ExitProgress) {
	t.Helper()
	q := change0052()
	q.NewDay = last
	if last == "" {
		q.Action = "CANCEL_EXIT"
	}
	c, err := q.Submit(q.Source, tick0052(22), ExitInterlock{})
	if err != nil {
		t.Fatal(err)
	}
	return c, ExitProgress{Current: q.Source, At: tick0052(27), Approval: "APPROVED", Execution: "READY"}
}

// TestPER0052InFlight 审批、执行受阻和未知未结时，旧日期继续停权，替代或另一改动均被拦。
func TestPER0052InFlight(t *testing.T) {
	c, p := pending0052(t, "")
	for _, step := range [][2]string{{"PENDING", ""}, {"BLOCKED", ""}, {"APPROVED", "READY"}, {"APPROVED", "BLOCKED"}, {"APPROVED", "CHECKING"}} {
		p.Approval, p.Execution = step[0], step[1]
		got, err := c.Progress(p)
		// 未知必须只查，其他在办状态也必须挡住下一份申请。
		want := ExitInterlock{Change: true, Unknown: p.Execution == "CHECKING"}
		if err != nil || got.Interlock != want || got.LastDay != p.Current.LastDay || !got.OriginalPassed || got.SealOriginal {
			t.Fatalf("在途 %v 误改原截止 %+v，错误 %v", step, got, err)
		}
		if _, err = change0052().Submit(p.Current, tick0052(24), got.Interlock); err == nil {
			t.Fatal("在途期间可再提改动")
		}
	}
}

// TestPER0052EndChange 未生效结束只解除本次互斥，旧截止和原单继续有效。
func TestPER0052EndChange(t *testing.T) {
	c, p := pending0052(t, "2026-12-31")
	for _, step := range [][2]string{{"RETURNED", ""}, {"WITHDRAWN", ""}, {"APPROVED", "TERMINATED"}} {
		p.Approval, p.Execution = step[0], step[1]
		got, err := c.Progress(p)
		want := ExitChangeDecision{LastDay: p.Current.LastDay, OriginalPassed: true}
		if err != nil || got != want {
			t.Fatalf("改动结束 %v 影响原安排 %+v", step, got)
		}
	}
}

// TestPER0052CrossDay 实际生效日等于新截止须复核恢复，晚一天只修历史且仍待确认。
func TestPER0052CrossDay(t *testing.T) {
	for _, last := range []string{"", "2026-12-26", "2026-12-27", "2026-12-31"} {
		c, p := pending0052(t, last)
		p.Execution = "APPLIED"
		got, err := c.Progress(p)
		// 取消生效才同步封原单，不再产生离职截止。
		want := ExitChangeDecision{LastDay: last, OriginalPassed: true, SealOriginal: last == "",
			HistoryOnly: last == "2026-12-26", NeedsRecovery: last != "2026-12-26"}
		if err != nil || got != want || c.original.SubmitBindingID != 11 {
			t.Fatalf("新截止 %q 结果 %+v，错误 %v", last, got, err)
		}
		// 原截止尚未过去，正常落地不做跨日恢复。
		p.At = tick0052(24)
		got, err = c.Progress(p)
		if err != nil || got != (ExitChangeDecision{LastDay: last, SealOriginal: last == ""}) {
			t.Fatalf("在截止当天提前触发恢复 %+v", got)
		}
	}
}

// TestPER0052Recheck 批准后首次跨日、申请人失权和已过期的同日草稿都不得直接执行。
func TestPER0052Recheck(t *testing.T) {
	c, p := pending0052(t, "2026-12-27")
	check := ExitRecheck{BindingID: 22, Authorized: true, Dates: change0052().Dates}
	if c.CanApply(p, check) {
		t.Fatal("跨日未重查现卡和全部范围却直接恢复")
	}
	check.RecoveryVerified = true
	if !c.CanApply(p, check) {
		t.Fatal("本次提出人核清恢复仍不能办理")
	}
	// 不能借用原提交人或他人权限，也不能在结果待核时重复执行。
	for _, bad := range []ExitRecheck{{BindingID: 11, Authorized: true, RecoveryVerified: true, Dates: check.Dates}, {BindingID: 22, RecoveryVerified: true, Dates: check.Dates}} {
		if c.CanApply(p, bad) {
			t.Fatal("沿用失效身份")
		}
	}
	p.Execution = "CHECKING"
	if c.CanApply(p, check) {
		t.Fatal("未知结果仍可重投")
	}
}

// TestPER0052StateGuard 只承认当前有效安排和同一申请的合法审批、执行组合。
func TestPER0052StateGuard(t *testing.T) {
	c, p := pending0052(t, "2026-12-31")
	for _, edit := range []func(*ExitProgress){
		func(v *ExitProgress) { v.Current.CutoffEpoch++ }, func(v *ExitProgress) { v.Current.State = "CONFIRMED" },
		func(v *ExitProgress) { v.At = time.Time{} }, func(v *ExitProgress) { v.Approval = "WITHDRAWN" },
		func(v *ExitProgress) { v.Execution = "OTHER" }, func(v *ExitProgress) { v.Approval = "PENDING"; v.Execution = "APPLIED" },
	} {
		bad := p
		edit(&bad)
		if got, err := c.Progress(bad); err == nil || got != (ExitChangeDecision{}) {
			t.Fatal("过期或不一致的执行依据未被拒绝")
		}
	}
}

// TestPER0052EarlyCutoff 改早后的截止已过但原截止未过，落地后仍须确认，不重开权限。
func TestPER0052EarlyCutoff(t *testing.T) {
	c, p := pending0052(t, "2026-12-22")
	p.At, p.Execution = tick0052(23), "APPLIED"
	got, err := c.Progress(p)
	want := ExitChangeDecision{LastDay: "2026-12-22", HistoryOnly: true}
	if err != nil || got != want {
		t.Fatalf("过期的提前改动判定错误 %+v，错误 %v", got, err)
	}
}

// TestPER0052MissingExecutionDates 原申请送审时的资料不能代表本次办理仍可改写。
func TestPER0052MissingExecutionDates(t *testing.T) {
	for _, last := range []string{"2026-12-31", ""} {
		c, p := pending0052(t, last)
		if c.CanApply(p, ExitRecheck{BindingID: 22, Authorized: true, RecoveryVerified: true}) {
			t.Errorf("日期依据缺失仍可办理 %q", last)
		}
	}
}

// TestPER0052SubmitMiddleLock 受影响的整段有锁时不能送审，含取消后重新开放的工作。
func TestPER0052SubmitMiddleLock(t *testing.T) {
	for _, last := range []string{"2026-12-31", ""} {
		q := change0052()
		q.NewDay = last
		if last == "" {
			q.Action = "CANCEL_EXIT"
		}
		q.Dates.Locked = []orgfacts.Period{{From: "2026-12-26", Until: "2026-12-27"}}
		denySubmit0052(t, q)
	}
}

// TestPER0052ExecutionLocks 提交后才启用的锁期逐段核查，紧邻改写区间的锁期不误拦。
func TestPER0052ExecutionLocks(t *testing.T) {
	for _, tc := range []struct {
		name  string // 锁期在改写区间中的位置。
		last  string // 新最后工作日，空表示取消。
		lock  string // 锁定的单个业务日。
		allow bool   // 是否不影响办理。
	}{
		{"延后中段", "2026-12-31", "2026-12-27", false}, {"新最后日", "2026-12-31", "2026-12-31", false},
		{"延后紧邻左侧", "2026-12-31", "2026-12-24", true}, {"延后紧邻右侧", "2026-12-31", "2027-01-01", true},
		{"提前中段", "2026-12-22", "2026-12-23", false}, {"提前新末日", "2026-12-22", "2026-12-22", false},
		{"提前原末日", "2026-12-22", "2026-12-24", false}, {"提前范围外", "2026-12-22", "2026-12-25", true},
		{"取消首日", "", "2026-12-25", false}, {"取消后续", "", "2027-01-15", false}, {"取消范围外", "", "2026-12-24", true},
	} {
		t.Run(tc.name, func(t *testing.T) { checkLock0052(t, tc.last, tc.lock, tc.allow) })
	}
}

// checkLock0052 审批和发起身份均有效，只改变本次办理时的锁期事实。
func checkLock0052(t *testing.T, last, lock string, allow bool) {
	t.Helper()
	c, p := pending0052(t, last)
	locked, err := BusinessPeriod(lock, lock)
	if err != nil {
		t.Fatal(err)
	}
	check := ExitRecheck{BindingID: 22, Authorized: true, RecoveryVerified: true, Dates: change0052().Dates}
	check.Dates.Locked = []orgfacts.Period{locked}
	if c.CanApply(p, check) != allow {
		t.Fatalf("末日 %q、锁定日 %s 预期可办 %t", last, lock, allow)
	}
}

// TestPER0052ExecutionFacts 办理前新增生效任职或日期事实有损时，旧的批准不再足以执行。
func TestPER0052ExecutionFacts(t *testing.T) {
	c, p := pending0052(t, "2026-12-22")
	check := ExitRecheck{BindingID: 22, Authorized: true, RecoveryVerified: true, Dates: change0052().Dates}
	check.Dates.Effective = []ExitMovement{{Kind: "SECONDMENT", Day: "2026-12-23"}}
	if c.CanApply(p, check) {
		t.Fatal("支援生效后仍能改到生效前")
	}
	// 回店不提高可选下界。
	check.Dates.Effective[0].Kind = "RETURN"
	if !c.CanApply(p, check) {
		t.Fatal("回店误阻改期")
	}
	check.Dates.Locked = []orgfacts.Period{{From: "2026-02-31"}}
	if c.CanApply(p, check) {
		t.Fatal("无效锁期被当作无锁")
	}
}

// TestPER0052CancelFinite 确定雇佣自然止日时，取消只检查实际恢复的期间。
func TestPER0052CancelFinite(t *testing.T) {
	c, p := pending0052(t, "")
	check := ExitRecheck{BindingID: 22, Authorized: true, RecoveryVerified: true, Dates: change0052().Dates}
	check.Dates.Until = "2027-01-01"
	check.Dates.Locked = []orgfacts.Period{{From: "2027-01-01"}}
	if !c.CanApply(p, check) {
		t.Fatal("自然结束后的锁期不应影响取消")
	}
	check.Dates.Locked[0].From = "2026-12-31"
	if c.CanApply(p, check) {
		t.Fatal("恢复范围内有锁仍能取消")
	}
}
