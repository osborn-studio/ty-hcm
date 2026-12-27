// P106 和 P112 固定两种先后，区分本人失权和关联审批占用。
package server_test

import (
	g "go-wind-admin/app/admin/service/internal/data/ent/hcmdirectgrant"
	b "go-wind-admin/app/admin/service/internal/data/ent/hcmpersonbinding"
	"go-wind-admin/pkg/entgo/viewer"
	"testing"
	"time"
)

// futureOrder0054 为改期、取消、退回独立授权，主办仍为原发起人。
func futureOrder0054(t *testing.T) *closing0017 {
	t.Helper()
	a := setupTermCatalog(t, func(items []object) []object {
		rows := exitCatalog52(items)
		extras := addReplacementReturn0054(rows)
		return extras[:len(extras)-1]
	})
	a.day = a.day.AddDate(0, 0, 2)
	c := approvedExit0017(t, a)
	// 在原批准之后单独授予关联事项的申请资格。
	installPool0015(t, a.fixture)
	reasonVault0016(t, c.officer)
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	agent := db.HcmDirectGrant.Query().Where(g.ItemID("per.exit_execute")).OnlyX(ctx)
	for _, name := range []string{"exit", "exit_replace", "cancel_exit", "reschedule_exit"} {
		perDirect(t, a.fixture, agent.UserID, name)
	}
	perDirect(t, a.fixture, a.account, "verify_exit_replacement")
	perDirect(t, a.fixture, a.account, "exit_return")
	return c
}

// TestPER0054CancelOrder 取消先送后失权，以及替代退回后重新单独申请取消。
func TestPER0054CancelOrder(t *testing.T) {
	for _, first := range []string{"cancel", "replace"} {
		t.Run(first, func(t *testing.T) {
			a := futureOrder0054(t)
			db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
			sent := object{}
			if first == "cancel" {
				sent = approvalConfirm(t, a.officer, a.change52("CANCEL_EXIT"))
			}
			db.HcmPersonBinding.UpdateOneID(a.row.OwnerBindingID).SetEndedAt(time.Now().UTC()).AddVersion(1).ExecX(ctx)
			if first == "replace" {
				sent = a.returnForCancel0054(t)
			}
			// 取消在审先排除新核实，批准后不再停权或确认。
			a.checker.call(t, approvalPath+"preview", entryAction(a.ready, "VERIFY_EXIT_REPLACEMENT"), 409)
			approvalConfirm(t, a.checker, approvalAction(sent, "APPROVE"))
			a.officer.call(t, approvalPath+"preview", entryAction(a.ready, "EXIT_REPLACE"), 409)
			if db.HcmPerDelivery.Query().OnlyX(ctx).State != "CANCELLED" || db.HcmPerExitCurrent.Query().OnlyX(ctx).ClosedAt == nil {
				t.Fatal("取消未关闭原意图")
			}
		})
	}
}

// returnForCancel0054 审批占用期内不接受任何关联改动。
func (a *closing0017) returnForCancel0054(t *testing.T) object {
	t.Helper()
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	approvalConfirm(t, a.checker, entryAction(a.ready, "VERIFY_EXIT_REPLACEMENT"))
	sent := approvalConfirm(t, a.officer, entryAction(a.ready, "EXIT_REPLACE"))
	for _, op := range []string{"CANCEL_EXIT", "RESCHEDULE_EXIT"} {
		a.officer.call(t, approvalPath+"preview", a.change52(op), 409)
	}
	back := approvalAction(sent, "RETURN")
	back["reason"] = "请重新核实"
	approvalConfirm(t, a.checker, back)
	// 退回前后的原工作、编制和下游事项完整保留。
	if db.HcmPerSeat.Query().OnlyX(ctx).State != "USED" || db.HcmPerDelivery.Query().OnlyX(ctx).State != "PENDING" || db.HcmPerHandoff.Query().ExistX(ctx) || db.HcmPerFollowup.Query().ExistX(ctx) {
		t.Fatal("退回变更原单")
	}
	return approvalConfirm(t, a.officer, a.change52("CANCEL_EXIT"))
}

// TestPER0054ConfirmedFirst 已完成确认才永久结束提交人绑定，不再允许替代。
func TestPER0054ConfirmedFirst(t *testing.T) {
	a := confirmEnv51(t, exitCatalog51)
	perDirect(t, a.fixture, a.account, "verify_exit_replacement")
	a.actualCut51(t)
	approvalConfirm(t, a.officer, entryAction(a.ready, "CONFIRM_EXIT"))
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	db.HcmPersonBinding.Update().Where(b.ID(a.row.OwnerBindingID)).SetEndedAt(time.Now().UTC()).AddVersion(1).ExecX(ctx)
	a.checker.call(t, approvalPath+"preview", entryAction(a.ready, "VERIFY_EXIT_REPLACEMENT"), 409)
}
