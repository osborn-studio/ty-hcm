// 确认只核实际停权回执，不二次触发收权。
package server_test

import (
	"go-wind-admin/app/admin/service/internal/data/ent/hcmcommand"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperdelivery"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperexitcurrent"
	"go-wind-admin/app/admin/service/internal/data/ent/user"
	"go-wind-admin/pkg/entgo/viewer"
	"strings"
	"testing"
	"time"
)

// exitCatalog51 明确增加单独确认权限。
func exitCatalog51(items []object) []object {
	return exitCatalog52(items)
}

// confirmItems51 给已登记的执行业务提供独立确认资格。
func confirmItems51(items []object) []object {
	fields := object{"employmentNo": []string{"read"}, "effectiveOn": []string{"read"}, "term": []string{"read"}}
	profile := object{"node": "execute", "flow": "confirm", "fields": fields, "states": []string{"READY"}}
	return append(items, object{"id": "per.confirm_exit", "action": "confirm_exit", "name": "确认离职", "resource": "personnel", "objects": items[0]["objects"], "profile": profile})
}

// confirmEnv51 使用实际终审单和独立权限。
func confirmEnv51(t *testing.T, items func([]object) []object) *closing0017 {
	t.Helper()
	a := approvedExit0017(t, setupTermCatalog(t, items))
	a.grantConfirm51(t)
	return a
}

// grantConfirm51 独立授予确认权，不继承处置权。
func (a *closing0017) grantConfirm51(t *testing.T) {
	t.Helper()
	ctx := viewer.NewSystemViewerContext(t.Context())
	uid := a.db.Client.User.Query().Where(user.Username("approval_agent")).OnlyIDX(ctx)
	perDirect(t, a.fixture, float64(uid), "confirm_exit")
}

// actualCut51 仅模拟 0050 已投递且取得成功回执的结果。
func (a *closing0017) actualCut51(t *testing.T) {
	t.Helper()
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	// 替代后旧投递已取消，只回报当前有效安排的停权结果。
	cur := db.HcmPerExitCurrent.Query().Where(hcmperexitcurrent.ClosedAtIsNil(), hcmperexitcurrent.State("PENDING")).OnlyX(ctx)
	db.HcmPerDelivery.Update().Where(hcmperdelivery.InstructionKey(*cur.CutKey)).SetState("SUCCESS").SetReceiptKey("cut-ack").SetReceiptRef("cut-proof").SetAttempt(1).AddVersion(1).ExecX(ctx)
	db.HcmPerExitCurrent.UpdateOneID(cur.ID).SetCutAt(time.Now().UTC()).AddVersion(1).ExecX(ctx)
}

// TestPER0051Confirm 各权限独立，停权前拒绝。回查不重退、不重建交接。
func TestPER0051Confirm(t *testing.T) {
	a := confirmEnv51(t, exitCatalog51)
	q := entryAction(a.ready, "CONFIRM_EXIT")
	a.reader.call(t, approvalPath+"preview", q, 403)
	a.officer.call(t, approvalPath+"preview", q, 409)
	a.actualCut51(t)
	out := approvalConfirm(t, a.officer, q)
	again := a.officer.call(t, approvalPath+"change", q, 200)
	if out["execution"] != "APPLIED" || again["executionVersion"] != out["executionVersion"] {
		t.Fatal("未按原号回查")
	}
	a.assertConfirmed51(t)
}

// assertConfirmed51 交接、跟进、实际释放和就业历史各自可查。
func (a *closing0017) assertConfirmed51(t *testing.T) {
	t.Helper()
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	c := db.HcmPerExitCurrent.Query().OnlyX(ctx)
	job := db.HcmPerEmployment.Query().OnlyX(ctx)
	seat := db.HcmPerSeat.Query().OnlyX(ctx)
	if c.State != "CONFIRMED" || job.ExitRef == nil || !job.ValidUntil.Equal(a.day) || seat.State != "RELEASED" || !seat.ValidUntil.Equal(a.day) {
		t.Fatal("未按原截止结束工作")
	}
	// 只有一份实际收权和一个确认命令。
	if db.HcmCommand.Query().Where(hcmcommand.ActionCode("PER_CONFIRM_EXIT")).CountX(ctx) != 1 || db.HcmPerDelivery.Query().CountX(ctx) != 1 {
		t.Fatal("重复确认或停权")
	}
	if db.HcmPerFollowup.Query().CountX(ctx) != 7 || db.HcmPerHandoff.Query().CountX(ctx) != 7 {
		t.Fatal("未逐项跟进")
	}
}

// TestPER0051Race 两个签名请求不能二次释放。
func TestPER0051Race(t *testing.T) {
	a := confirmEnv51(t, exitCatalog51)
	a.actualCut51(t)
	pair := *a.approvalEnv
	pair.reader, pair.checker = a.officer, a.officer
	pair.compete(t, pendingAction(t, a.officer, entryAction(a.ready, "CONFIRM_EXIT")), pendingAction(t, a.officer, entryAction(a.ready, "CONFIRM_EXIT")))
	a.assertConfirmed51(t)
}

// TestPER0051ChangeRace 跨截止的过期改动签名与新确认同时提交，只能办成一笔。
func TestPER0051ChangeRace(t *testing.T) {
	for _, action := range []string{"RESCHEDULE_EXIT", "CANCEL_EXIT"} {
		t.Run(action, func(t *testing.T) {
			a := confirmEnv51(t, exitCatalog51)
			perDirect(t, a.fixture, a.userID, strings.ToLower(action))
			db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
			original := db.HcmPerExitCurrent.Query().OnlyX(ctx)
			db.HcmPerExitCurrent.UpdateOne(original).SetLastDay(a.day.AddDate(0, 0, 1)).AddVersion(1).ExecX(ctx)
			late := pendingAction(t, a.reader, a.change52(action))
			// 恢复真实截止和收权事实后，过期签名仍必须走主库互斥。
			db.HcmPerExitCurrent.UpdateOne(original).SetLastDay(original.LastDay).AddVersion(1).ExecX(ctx)
			a.actualCut51(t)
			pair := *a.approvalEnv
			pair.checker = a.officer
			pair.compete(t, late, pendingAction(t, a.officer, entryAction(a.ready, "CONFIRM_EXIT")))
			a.assertConfirmed51(t)
		})
	}
}

// TestPER0051Recheck 已签名后原提交人失权禁止改由确认人接续。
func TestPER0051Recheck(t *testing.T) {
	a := confirmEnv51(t, exitCatalog51)
	a.actualCut51(t)
	q := pendingAction(t, a.officer, entryAction(a.ready, "CONFIRM_EXIT"))
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	db.HcmPersonBinding.UpdateOneID(a.row.OwnerBindingID).SetEndedAt(time.Now().UTC().Add(-time.Second)).SetEvidenceRef("identity-ended").ExecX(ctx)
	a.officer.call(t, approvalPath+"change", q, 409)
	if db.HcmPerHandoff.Query().ExistX(ctx) || db.HcmPerSeat.Query().OnlyX(ctx).State != "USED" {
		t.Fatal("失权仍生效")
	}
}

// TestPER0051NoBypass 已登记离职必须先取得实际停权成功回执，再由专用确认生效。
func TestPER0051NoBypass(t *testing.T) {
	a := confirmEnv51(t, exitCatalog51)
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	for _, state := range []string{"PENDING", "CHECKING", "FAILED"} {
		t.Run(state, func(t *testing.T) {
			if state != "PENDING" {
				db.HcmPerDelivery.Update().SetState(state).SetAttempt(1).AddVersion(1).ExecX(ctx)
			}
			// 两个入口都不能把失败或尚未核实的停权当作成功。
			a.officer.call(t, approvalPath+"preview", entryAction(a.ready, "CONFIRM_EXIT"), 409)
			a.officer.call(t, approvalPath+"preview", entryAction(a.ready, "DISPATCH"), 409)
			a.exitReady0017(t)
		})
	}
	if db.HcmPerEmployment.Query().OnlyX(ctx).ExitRef != nil || db.HcmPerSeat.Query().OnlyX(ctx).State != "USED" || db.HcmPerHandoff.Query().ExistX(ctx) {
		t.Fatal("停权未明即关账")
	}
}
