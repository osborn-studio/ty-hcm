// 真实确认与替代竞争，旧提交和已完成审批的资格不传给新安排。
package server_test

import (
	"testing"
	"time"

	"go-wind-admin/app/admin/service/internal/data/ent/hcmcommand"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmdirectgrant"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperdelivery"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperexitcurrent"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperinvolvement"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmpersonbinding"
	"go-wind-admin/pkg/entgo/viewer"
)

// confirmReplacement0054 原提交人在权时先取得确认预览，此后原绑定永久结束才可核实及签署替代。
func confirmReplacement0054(t *testing.T) (*closing0017, object, object) {
	t.Helper()
	a := confirmEnv51(t, exitCatalog51)
	installPool0015(t, a.fixture)
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	agent := db.HcmDirectGrant.Query().Where(hcmdirectgrant.ItemID("per.exit_execute")).OnlyX(ctx)
	grant := perDirect(t, a.fixture, agent.UserID, "exit")
	perDirect(t, a.fixture, agent.UserID, "exit_replace")
	perDirect(t, a.fixture, a.account, "verify_exit_replacement")
	a.actualCut51(t)
	a.officer.call(t, approvalPath+"preview", entryAction(a.ready, "DISPATCH"), 409)
	prior := pendingAction(t, a.officer, entryAction(a.ready, "CONFIRM_EXIT"))
	// 两份签名均取自真实入口，不伪造同一绑定同时在权和失权。
	db.HcmPersonBinding.UpdateOneID(a.row.OwnerBindingID).SetEndedAt(time.Now().UTC()).AddVersion(1).ExecX(ctx)
	approvalConfirm(t, a.checker, entryAction(a.ready, "VERIFY_EXIT_REPLACEMENT"))
	return a, prior, grant
}

// TestPER0054ConfirmRace 确认和替代两份签署同时提交，旧确认不能消耗实占或生成交接。
func TestPER0054ConfirmRace(t *testing.T) {
	a, prior, _ := confirmReplacement0054(t)
	next := pendingAction(t, a.officer, entryAction(a.ready, "EXIT_REPLACE"))
	win, _ := perContentionWinner(t, perContentionRun(t, a.officer, prior, next))
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	if win.action["action"] != "EXIT_REPLACE" || win.reply["state"] != "PENDING" || db.HcmPerHandoff.Query().ExistX(ctx) ||
		db.HcmPerSeat.Query().OnlyX(ctx).State != "USED" || db.HcmPerExitCurrent.Query().OnlyX(ctx).RevisionID != a.row.ID {
		t.Fatal("过期确认抢先结清或改变原安排")
	}
	a.officer.call(t, approvalPath+"preview", entryAction(a.ready, "CONFIRM_EXIT"), 409)
}

// TestPER0054ConfirmReplacementHTTP 原人和已办审批人失权均不拦确认，新提交人暂失办理权只能等其恢复。
func TestPER0054ConfirmReplacementHTTP(t *testing.T) {
	a, _, grant := confirmReplacement0054(t)
	sent := approvalConfirm(t, a.officer, entryAction(a.ready, "EXIT_REPLACE"))
	ready := approvalConfirm(t, a.checker, approvalAction(sent, "APPROVE"))
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	signer := independentOfficer0054(t, a)
	b := db.HcmPersonBinding.Query().Where(hcmpersonbinding.PersonKey("m4")).OnlyX(ctx)
	perDirect(t, a.fixture, b.UserID, "confirm_exit")
	reviewer := db.HcmPerInvolvement.Query().Where(hcmperinvolvement.RoleCode("REVIEW")).OnlyX(ctx)
	db.HcmPersonBinding.UpdateOneID(reviewer.RoleBindingID).SetEndedAt(time.Now().UTC()).AddVersion(1).ExecX(ctx)
	// 已封的原离职不能再确认，只核当前提交人现权。
	signer.call(t, approvalPath+"preview", entryAction(a.ready, "CONFIRM_EXIT"), 409)
	a.checkNewBinding0054(t, signer, grant, ready)
	q := entryAction(ready, "CONFIRM_EXIT")
	out := approvalConfirm(t, signer, q)
	replay := signer.call(t, approvalPath+"change", q, 200)
	if out["execution"] != "APPLIED" || out["executionVersion"] != replay["executionVersion"] {
		t.Fatal("新确认未生效或重复受理")
	}
	assertConfirmed0054(t, a)
}

// checkNewBinding0054 原绑定本人恢复授权后才可继续，独立确认人不代签办理资格。
func (a *closing0017) checkNewBinding0054(t *testing.T, signer *fixture, grant, ready object) {
	t.Helper()
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	c := db.HcmPerExitCurrent.Query().Where(hcmperexitcurrent.ClosedAtIsNil()).OnlyX(ctx)
	b := db.HcmPersonBinding.GetX(ctx, c.SubmitBindingID)
	if b.PersonKey != "m3" {
		t.Fatal("不是替代申请人的绑定")
	}
	// 实际收回并重新核准原绑定的离职权限。
	revoke := directRequest(t, a.fixture, b.UserID, "REVOKE")
	revoke["recordId"], revoke["recordVersion"] = grant["id"], grant["version"]
	directCommit(t, a.fixture, revoke)
	signer.call(t, approvalPath+"preview", entryAction(ready, "CONFIRM_EXIT"), 409)
	perDirect(t, a.fixture, b.UserID, "exit")
}

// assertConfirmed0054 原工作只停权和释放一次，交接和跟进逐项唯一。
func assertConfirmed0054(t *testing.T, a *closing0017) {
	t.Helper()
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	cut := db.HcmPerExitCurrent.Query().Where(hcmperexitcurrent.State("CONFIRMED")).OnlyX(ctx)
	seat := db.HcmPerSeat.Query().OnlyX(ctx)
	if cut.SubmitBindingID == a.row.OwnerBindingID || seat.State != "RELEASED" || seat.ValidUntil == nil || !seat.ValidUntil.Equal(a.day) ||
		db.HcmCommand.Query().Where(hcmcommand.ActionCode("PER_CONFIRM_EXIT")).CountX(ctx) != 1 ||
		db.HcmPerDelivery.Query().Where(hcmperdelivery.InstructionKey(*cut.CutKey)).CountX(ctx) != 1 ||
		db.HcmPerFollowup.Query().CountX(ctx) != len(exitList()) || db.HcmPerHandoff.Query().CountX(ctx) != len(exitList()) {
		t.Fatal("确认重复停权、交接或释放")
	}
}
