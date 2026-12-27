// 改期、取消和替代均从各自真实预览进入，企业锁后只留一份在审申请。
package server_test

import (
	"testing"
	"time"

	"go-wind-admin/app/admin/service/internal/data/ent/hcmdirectgrant"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperdocket"
	"go-wind-admin/pkg/entgo/viewer"
)

// futureReplacement0054 由另一获权 HR 同时具备三种独立申请资格，原提交人已正式失权。
func futureReplacement0054(t *testing.T) *closing0017 {
	t.Helper()
	a := futureExit52(t)
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	agent := db.HcmDirectGrant.Query().Where(hcmdirectgrant.ItemID("per.exit_execute")).OnlyX(ctx)
	for _, action := range []string{"exit", "exit_replace", "reschedule_exit", "cancel_exit"} {
		perDirect(t, a.fixture, agent.UserID, action)
	}
	perDirect(t, a.fixture, a.account, "verify_exit_replacement")
	db.HcmPersonBinding.UpdateOneID(a.row.OwnerBindingID).SetEndedAt(time.Now().UTC()).AddVersion(1).ExecX(ctx)
	approvalConfirm(t, a.checker, entryAction(a.ready, "VERIFY_EXIT_REPLACEMENT"))
	return a
}

// TestPER0054ChangeRace 真实改期和取消各与替代竞争，失败事务不能遗留审批或提前改动原截止。
func TestPER0054ChangeRace(t *testing.T) {
	for _, op := range []string{"RESCHEDULE_EXIT", "CANCEL_EXIT"} {
		t.Run(op, func(t *testing.T) {
			a := futureReplacement0054(t)
			r := pendingAction(t, a.officer, entryAction(a.ready, "EXIT_REPLACE"))
			c := pendingAction(t, a.officer, a.change52(op))
			win, _ := perContentionWinner(t, perContentionRun(t, a.officer, r, c))
			db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
			active := db.HcmPerDocket.Query().Where(hcmperdocket.Stage("PENDING")).OnlyX(ctx)
			cut := db.HcmPerExitCurrent.Query().OnlyX(ctx)
			// 任何一方胜出，另一方重新预览仍须被拦。
			if active.Kind != win.action["action"] || cut.RevisionID != a.row.ID || cut.CutoffEpoch != 1 || cut.ClosedAt != nil {
				t.Fatal("并发后原截止或在办不符")
			}
			a.officer.call(t, approvalPath+"preview", entryAction(a.ready, "EXIT_REPLACE"), 409)
			a.officer.call(t, approvalPath+"preview", a.change52(op), 409)
		})
	}
}

// TestPER0054ExitFields 核实和替代均拒绝夹带新截止、撤销意图和空改动对象。
func TestPER0054ExitFields(t *testing.T) {
	a := futureReplacement0054(t)
	for _, change := range []object{{}, {"lastDay": a.day.Format(time.DateOnly)}, {"revoke": true}} {
		for action, actor := range map[string]*fixture{"VERIFY_EXIT_REPLACEMENT": a.checker, "EXIT_REPLACE": a.officer} {
			q := entryAction(a.ready, action)
			q["exitChange"] = change
			actor.call(t, approvalPath+"preview", q, 400)
		}
	}
}
