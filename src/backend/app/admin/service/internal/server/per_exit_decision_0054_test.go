// 用真实待办核查替代终审和退撤，全程回读同一隔离库。
package server_test

import (
	"fmt"
	"testing"

	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmexecution"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperdelivery"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperexitcurrent"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperinstruction"
	"go-wind-admin/pkg/entgo/viewer"
)

// TestPER0054LeaveOriginal 退回和撤回均不得动原截止、指令及实际办理人。
func TestPER0054LeaveOriginal(t *testing.T) {
	a := verified0054(t)
	for _, op := range []string{"RETURN", "WITHDRAW"} {
		sent := approvalConfirm(t, a.officer, entryAction(a.ready, "EXIT_REPLACE"))
		q := approvalAction(sent, op)
		f := a.officer
		if op == "RETURN" {
			q["reason"] = "请重新核实"
			f = a.checker
		}
		approvalConfirm(t, f, q)
		// 退撤只归还关联申请的占用。
		db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
		cut := db.HcmPerExitCurrent.Query().OnlyX(ctx)
		original := db.HcmExecution.Query().Where(hcmexecution.RevisionID(a.row.ID)).OnlyX(ctx)
		if cut.ClosedAt != nil || cut.RevisionID != a.row.ID || cut.SubmitBindingID != a.row.OwnerBindingID || original.State != "READY" {
			t.Fatal("退撤替代影响了原安排")
		}
	}
}

// TestPER0054RecheckLoss 终审前失权版本变化，旧证据和旧预览均应失效。
func TestPER0054RecheckLoss(t *testing.T) {
	a := verified0054(t)
	sent := approvalConfirm(t, a.officer, entryAction(a.ready, "EXIT_REPLACE"))
	q := pendingAction(t, a.checker, approvalAction(sent, "APPROVE"))
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	db.HcmPersonBinding.UpdateOneID(a.row.OwnerBindingID).AddVersion(1).ExecX(ctx)
	a.checker.call(t, approvalPath+"change", q, 409)
	a.checker.call(t, approvalPath+"preview", approvalAction(sent, "APPROVE"), 409)
	if db.HcmPerExitCurrent.Query().OnlyX(ctx).ClosedAt != nil {
		t.Fatal("终审失败不应关闭原安排")
	}
}

// TestPER0054ReplaceApprovalHTTP 两次申请和同一待办两次独立终审各只成功一笔。
func TestPER0054ReplaceApprovalHTTP(t *testing.T) {
	a := verified0054(t)
	req := func() object { return pendingAction(t, a.officer, entryAction(a.ready, "EXIT_REPLACE")) }
	sent, _ := perContentionWinner(t, perContentionRun(t, a.officer, req(), req()))
	sign := func() object { return pendingAction(t, a.checker, approvalAction(sent.reply, "APPROVE")) }
	ok, _ := perContentionWinner(t, perContentionRun(t, a.checker, sign(), sign()))
	requireSwitched0054(t, a, ok.reply)
}

// requireSwitched0054 一条有效安排、一个新执行和同一项停权意图。
func requireSwitched0054(t *testing.T, a *closing0017, done object) {
	t.Helper()
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	original := db.HcmExecution.Query().Where(hcmexecution.RevisionID(a.row.ID)).OnlyX(ctx)
	ins := db.HcmPerInstruction.Query().Where(hcmperinstruction.ExecutionID(original.ID)).OnlyX(ctx)
	if original.State != "TERMINATED" || original.TerminateCommandID == nil || ins.SealedAt == nil {
		t.Fatal("批准未封存原执行和指令")
	}
	requireUnique0054(t, a, done)
}

// requireUnique0054 已封存的执行不得留下第二项有效安排。
func requireUnique0054(t *testing.T, a *closing0017, done object) {
	t.Helper()
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	original := db.HcmExecution.Query().Where(hcmexecution.RevisionID(a.row.ID)).OnlyX(ctx)
	old := db.HcmPerExitCurrent.Query().Where(hcmperexitcurrent.RevisionID(a.row.ID)).OnlyX(ctx)
	now := db.HcmPerExitCurrent.Query().Where(hcmperexitcurrent.ClosedAtIsNil()).OnlyX(ctx)
	next := db.HcmExecution.Query().Where(hcmexecution.RevisionID(now.RevisionID)).OnlyX(ctx)
	// 保留原日和代次，原指令不再有效，责任人只取新修订提交人。
	if old.ClosedAt == nil || now.PriorID == nil || *now.PriorID != old.ID || now.State != "PENDING" || fmt.Sprint(now.RevisionID) != done["revisionId"] {
		t.Fatal("未按原日切换到唯一新安排")
	}
	if now.CutoffEpoch != old.CutoffEpoch || !now.LastDay.Equal(old.LastDay) || now.SubmitBindingID == old.SubmitBindingID || now.SubmitBindingID != next.InitiatorBindingID || next.State != "READY" || !next.DueAt.Equal(original.DueAt) {
		t.Fatal("未按原日切换到唯一新安排")
	}
	requireCutSwitch0054(t, a, old, now)
}

// requireCutSwitch0054 原停权已执行时替代继承原回执，否则另立唯一新意图。
func requireCutSwitch0054(t *testing.T, a *closing0017, old, now *ent.HcmPerExitCurrent) {
	t.Helper()
	if old.CutAt != nil {
		if *now.CutKey != *old.CutKey || now.CutAt == nil || !now.CutAt.Equal(*old.CutAt) {
			t.Fatal("已执行停权未继承原回执和时刻")
		}
		requireInherited0054(t, a, *now.CutKey)
		return
	}
	if *now.CutKey == *old.CutKey {
		t.Fatal("新截止未另立意图")
	}
	requireIntent0054(t, a, *now.CutKey, *old.CutKey)
}

// requireInherited0054 已执行的原停权只保留一份成功意图，替代不再生成新投递。
func requireInherited0054(t *testing.T, a *closing0017, key string) {
	t.Helper()
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	rows := db.HcmPerDelivery.Query().Where(hcmperdelivery.Kind("EXIT_CUT")).AllX(ctx)
	if len(rows) != 1 || rows[0].InstructionKey != key || rows[0].State != "SUCCESS" || rows[0].Attempt != 1 || rows[0].ReceiptKey == nil || rows[0].ReceiptRef == nil {
		t.Fatal("替代重复生成停权意图或改写已执行回执")
	}
}

// requireIntent0054 旧待发意图保留原修订，只有新意图可执行。
func requireIntent0054(t *testing.T, a *closing0017, key, old string) {
	t.Helper()
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	intent := db.HcmPerDelivery.Query().Where(hcmperdelivery.Kind("EXIT_CUT"), hcmperdelivery.State("PENDING")).OnlyX(ctx)
	prior := db.HcmPerDelivery.Query().Where(hcmperdelivery.Kind("EXIT_CUT"), hcmperdelivery.State("CANCELLED")).OnlyX(ctx)
	if intent.InstructionKey != key || intent.Attempt != 0 || prior.Attempt != 0 || prior.InstructionKey != old || *prior.RevisionID != a.row.ID || *intent.RevisionID == a.row.ID || !intent.NextAt.Equal(prior.NextAt) {
		t.Fatal("替代导致重复停权")
	}
}

// TestPER0054DispatchRace 原提交有权时的执行预览和失权后替代同时确认，只能受理替代。
func TestPER0054DispatchRace(t *testing.T) {
	a, prior, _ := confirmReplacement0054(t)
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	// 通用派发不得借用在权时的专用确认签名。
	prior["action"] = "DISPATCH"
	next := pendingAction(t, a.officer, entryAction(a.ready, "EXIT_REPLACE"))
	// 两个独立请求同时提交，不用先后顺序代替竞争。
	win, _ := perContentionWinner(t, perContentionRun(t, a.officer, prior, next))
	old := db.HcmExecution.Query().Where(hcmexecution.RevisionID(a.row.ID)).OnlyX(ctx)
	if win.action["action"] != "EXIT_REPLACE" || old.State != "READY" || old.AttemptNo != 0 || db.HcmPerHandoff.Query().ExistX(ctx) {
		t.Fatal("失效执行抢先派发或重复交接")
	}
}
