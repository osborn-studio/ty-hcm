// 人事执行通过现有审批 HTTP 入口办理，所有身份、依据、指令和回执均来自独立测试库。
package server_test

import (
	"go-wind-admin/app/admin/service/internal/data/ent/hcmdirectgrant"
	"go-wind-admin/pkg/entgo/viewer"
	"testing"
)

// registeredExecution 使用已登记的真实批准、现时授权及独立处置人。
type registeredExecution struct {
	*takeoverSample        // 复用同一原单的办理记录和合成身份。
	spec            object // 本地处理方实际批准依据。
	ready           object // 终审回执。
}

// execution0017 先真实送审，给终审提供本次登记，审批步骤只建一个原执行。
func execution0017(t *testing.T) *registeredExecution {
	t.Helper()
	a := approvalAt(t, func(items []object) []object {
		items[0]["objects"].([]object)[0]["key"] = "4001"
		return executionItems(items)
	}, "4001")
	officer := a.approvalAgent(t, "execute", "terminate")
	spec := onboardFixture(t, a)
	sent := a.submitApproval(t)
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	row := db.HcmRevision.Query().OnlyX(ctx)
	d := seedDocket0016(t, a, row)
	got := approvalConfirm(t, a.checker, approvalAction(sent, "APPROVE"))
	sample := &takeoverSample{approvalEnv: a, officer: officer, docket: d, before: db.HcmRevision.GetX(ctx, row.ID)}
	return &registeredExecution{sample, spec, got}
}

// enableArrival0017 亲验人的到岗执行权与代录、原经办权分开授予。
func (a *registeredExecution) enableArrival0017(t *testing.T) {
	t.Helper()
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	maker := db.HcmDirectGrant.Query().Where(hcmdirectgrant.MembershipID(a.docket.OwnerMember), hcmdirectgrant.ItemID("per.entry")).OnlyX(ctx)
	perDirect(t, a.fixture, float64(maker.UserID), "execute")
	a.confirmArrival(t)
}

// TestPER0017Atomic 真实确认、实际人员、事件、执行回执和预占同成败。
func TestPER0017Atomic(t *testing.T) {
	a := execution0017(t)
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	authorizeOnboard(t, a.approvalEnv, a.spec)
	q := entryAction(a.ready, "DISPATCH")
	a.reader.call(t, approvalPath+"preview", q, 403)
	a.officer.call(t, approvalPath+"preview", q, 409)
	a.enableArrival0017(t)
	// 真实确认后模拟登记事件失败，核对事务回滚。
	intent := pendingAction(t, a.reader, q)
	rejectPER0010Event(db)
	a.reader.call(t, approvalPath+"change", intent, 503)
	if db.HcmExecution.Query().OnlyX(ctx).AttemptNo != 0 || db.HcmPerEvidence.Query().ExistX(ctx) {
		t.Fatal("登记事件回滚后遗留投递或证据")
	}
	got := a.reader.call(t, approvalPath+"change", intent, 200)
	if got["execution"] != "APPLIED" {
		t.Fatal("确认后未完成实际入职", got["execution"], got["issue"])
	}
	a.checkApplied0017(t, intent)
}

// checkApplied0017 原命令重试仅回读已有结果，不重发、不重建人、不释放。
func (a *registeredExecution) checkApplied0017(t *testing.T, q object) {
	t.Helper()
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	a.reader.call(t, approvalPath+"change", q, 200)
	verifyOnboard(t, a.approvalEnv)
	e := db.HcmExecution.Query().OnlyX(ctx)
	ins := db.HcmPerInstruction.Query().OnlyX(ctx)
	if e.AttemptNo != 1 || e.ReceiptKey == nil || ins.ExecutionID != e.ID || ins.SealedAt == nil || ins.CurrentBlockID != nil || ins.Generation != 1 || db.HcmPerEvidence.Query().CountX(ctx) < 2 {
		t.Fatal("投递与处理回执、有效代或封代不一致")
	}
}

// TestPER0017Checking 未明只能复查原尝试，未知回执不得释放，迟到成功后旧终止无效。
func TestPER0017Checking(t *testing.T) {
	a := execution0017(t)
	a.enableArrival0017(t)
	p := entryProbe()
	p.install(a.reader)
	q := entryAction(a.ready, "DISPATCH")
	got := approvalConfirm(t, a.reader, q)
	if got["execution"] != "CHECKING" || len(p.calls) != 1 {
		t.Fatal("处理方失联后未保留原尝试")
	}
	// 未知结果只准回查原号，不能复发或终止。
	a.reader.call(t, approvalPath+"change", q, 200)
	a.reader.call(t, approvalPath+"preview", entryAction(got, "DISPATCH"), 409)
	a.officer.call(t, approvalPath+"preview", endRequest(got), 409)
	p.outcome = "UNKNOWN"
	more := approvalConfirm(t, a.reader, entryAction(got, "CHECK"))
	if more["executionVersion"] != got["executionVersion"] {
		t.Fatal("未知回查推进了执行版本")
	}
	a.checkLate0017(t, p, got)
}

// checkLate0017 查实成功后同一命令重放只读结果，旧指令不能被关闭或重复投递。
func (a *registeredExecution) checkLate0017(t *testing.T, p *executionProbe, got object) {
	t.Helper()
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	if db.HcmPerClaim.Query().OnlyX(ctx).State != "OPEN" || db.HcmPerSeat.Query().OnlyX(ctx).State != "HELD" {
		t.Fatal("未明提前释放")
	}
	// 按原号收到迟到成功时，重复回查不能再次采用。
	p.outcome = "APPLIED"
	q := entryAction(got, "CHECK")
	result := approvalConfirm(t, a.reader, q)
	a.reader.call(t, approvalPath+"change", q, 200)
	if result["execution"] != "APPLIED" || len(p.calls) != 3 || p.calls[1].Mode != "CHECK" || p.calls[2].Mode != "CHECK" || p.calls[0].Identity != p.calls[2].Identity || p.calls[0].Attempt != p.calls[2].Attempt {
		t.Fatal("未按原号核清成功")
	}
	a.officer.call(t, approvalPath+"preview", endRequest(got), 409)
	if db.HcmPerClaim.Query().OnlyX(ctx).State != "APPLIED" || db.HcmPerEffect.Query().CountX(ctx) != 1 || db.HcmPerSeat.Query().OnlyX(ctx).State == "RELEASED" {
		t.Fatal("成功后占用被退还")
	}
}

// TestPER0017NotApplied 回查证明原号已封后才登记受阻，恢复不会自动再投。
func TestPER0017NotApplied(t *testing.T) {
	a := execution0017(t)
	a.enableArrival0017(t)
	p := entryProbe()
	p.install(a.reader)
	out := approvalConfirm(t, a.reader, entryAction(a.ready, "DISPATCH"))
	p.outcome = "NOT_APPLIED"
	b := approvalConfirm(t, a.reader, entryAction(out, "CHECK"))
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	if b["execution"] != "BLOCKED" || db.HcmPerInstruction.Query().OnlyX(ctx).CurrentBlockID == nil || db.HcmPerClaim.Query().OnlyX(ctx).State != "OPEN" {
		t.Fatal("未生效封止回执没有登记受阻或误释来源")
	}
	// 恢复只清除受阻指针，须另行派发才可递增尝试号。
	ready := approvalConfirm(t, a.reader, entryAction(b, "RESTORE"))
	if ready["execution"] != "READY" || len(p.calls) != 2 || db.HcmPerInstruction.Query().OnlyX(ctx).CurrentBlockID != nil {
		t.Fatal("恢复未清指针或擅自重投")
	}
	p.outcome = "APPLIED"
	done := approvalConfirm(t, a.reader, entryAction(ready, "DISPATCH"))
	if done["execution"] != "APPLIED" || len(p.calls) != 3 || p.calls[2].Attempt != 2 || p.calls[2].Identity != p.calls[0].Identity {
		t.Fatal("重新确认后未按同指令推进第二次尝试")
	}
}

// TestPER0017NoShow 到岗有权者核实确未到，留不可变事实和原因，释放仅限原单。
func TestPER0017NoShow(t *testing.T) {
	a := execution0017(t)
	a.spec["arrivalState"] = "CANCELLED"
	authorizeOnboard(t, a.approvalEnv, a.spec)
	reasonVault0016(t, a.officer)
	q := cancel0017(a.ready, "NO_SHOW")
	a.reader.call(t, approvalPath+"preview", q, 403)
	out := approvalConfirm(t, a.officer, q)
	a.officer.call(t, approvalPath+"change", q, 200)
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	if out["execution"] != "TERMINATED" || db.HcmPerArrival.Query().OnlyX(ctx).Kind != "NO_SHOW" || db.HcmPerClaim.Query().OnlyX(ctx).State != "RELEASED" || db.HcmPerExclusion.Query().OnlyX(ctx).ClosedAt == nil || db.HcmPerInstruction.Query().OnlyX(ctx).SealedAt == nil || db.HcmPerSeat.Query().OnlyX(ctx).State != "RELEASED" || db.HcmExecution.Query().OnlyX(ctx).AttemptNo != 0 {
		t.Fatal("未入职未原子封代、记事实和退还占用")
	}
}

// TestPER0017RepeatedSeal 连续两轮查实未生效后，同一指令仍能经人工恢复完成第三次办理。
func TestPER0017RepeatedSeal(t *testing.T) {
	a := execution0017(t)
	a.enableArrival0017(t)
	p := entryProbe()
	p.install(a.reader)
	// 两轮均先模拟投递失联，再凭本轮尝试的封止回执登记受阻。
	ready := a.sealedAttempt(t, p, a.ready)
	ready = a.sealedAttempt(t, p, ready)
	p.outcome = "APPLIED"
	done := approvalConfirm(t, a.reader, entryAction(ready, "DISPATCH"))
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	// 重放不再联系处理方，前两轮的失败不能使成功重复采用。
	if done["execution"] != "APPLIED" || len(p.calls) != 5 || p.calls[4].Attempt != 3 || p.calls[4].Identity != p.calls[0].Identity ||
		db.HcmPerEffect.Query().CountX(ctx) != 1 || db.HcmExecution.Query().OnlyX(ctx).AttemptNo != 3 {
		t.Fatal("未按同指令第三次尝试唯一采用")
	}
}

// sealedAttempt 复核原号并重放，受阻保留来源，恢复不得自行投递。
func (a *registeredExecution) sealedAttempt(t *testing.T, p *executionProbe, ready object) object {
	t.Helper()
	p.outcome = ""
	pending := approvalConfirm(t, a.reader, entryAction(ready, "DISPATCH"))
	p.outcome = "NOT_APPLIED"
	q := entryAction(pending, "CHECK")
	blocked := approvalConfirm(t, a.reader, q)
	again := a.reader.call(t, approvalPath+"change", q, 200)
	// 当前指针必须切到本次受阻记录且没有提前释放。
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	if blocked["execution"] != "BLOCKED" || again["executionVersion"] != blocked["executionVersion"] ||
		db.HcmPerInstruction.Query().OnlyX(ctx).CurrentBlockID == nil || db.HcmPerClaim.Query().OnlyX(ctx).State != "OPEN" {
		t.Fatal("本轮封止未登记受阻或重放改变了状态")
	}
	return approvalConfirm(t, a.reader, entryAction(blocked, "RESTORE"))
}
