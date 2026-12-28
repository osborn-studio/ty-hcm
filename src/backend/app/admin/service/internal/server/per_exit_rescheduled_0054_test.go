// 先发生的改期必须覆盖旧截止，替代不得把日期改回第一次批准的版本。
package server_test

import (
	"go-wind-admin/app/admin/service/internal/data/ent/hcmdirectgrant"
	"testing"
	"time"

	"go-wind-admin/app/admin/service/internal/data/ent/hcmperdelivery"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperexitcurrent"
	"go-wind-admin/pkg/entgo/viewer"
)

// TestPER0054AfterReschedule 在办时拦截替代。改期已生效后仅接受新代核实，替代仍由另一申请人负责。
func TestPER0054AfterReschedule(t *testing.T) {
	a := futureReplacement0054(t)
	old := pendingAction(t, a.officer, entryAction(a.ready, "EXIT_REPLACE"))
	sent := approvalConfirm(t, a.officer, a.change52("RESCHEDULE_EXIT"))
	a.officer.call(t, approvalPath+"preview", entryAction(a.ready, "EXIT_REPLACE"), 409)
	a.approve52(t, sent)
	extendExitScope0054(t, a)
	a.officer.call(t, approvalPath+"change", old, 409)
	a.officer.call(t, approvalPath+"preview", entryAction(a.ready, "EXIT_REPLACE"), 409)
	assertReplacementDate0054(t, a, a.checker, "VERIFY_EXIT_REPLACEMENT")
	approvalConfirm(t, a.checker, entryAction(a.ready, "VERIFY_EXIT_REPLACEMENT"))
	assertReplacementDate0054(t, a, a.officer, "EXIT_REPLACE")
	next := approvalConfirm(t, a.officer, entryAction(a.ready, "EXIT_REPLACE"))
	done := approvalConfirm(t, a.checker, approvalAction(next, "APPROVE"))
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	// 改期只升一次代，替代不能从旧核准件复原上一个日期。
	active := db.HcmPerExitCurrent.Query().Where(hcmperexitcurrent.ClosedAtIsNil()).OnlyX(ctx)
	due := db.HcmPerDelivery.Query().Where(hcmperdelivery.State("PENDING")).OnlyX(ctx)
	if active.CutoffEpoch != 2 || !active.LastDay.Equal(a.day.AddDate(0, 0, 3)) || active.SubmitBindingID == a.row.OwnerBindingID ||
		done["effectiveOn"] != a.day.AddDate(0, 0, 4).Format(time.DateOnly) || *due.RevisionID != active.RevisionID || due.InstructionKey != *active.CutKey {
		t.Fatal("替代未接续最新改期")
	}
}

// extendExitScope0054 通过正式撤销和直授覆盖新的业务范围。原提交人的结束绑定不恢复。
func extendExitScope0054(t *testing.T, a *closing0017) {
	t.Helper()
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	rows := db.HcmDirectGrant.Query().Where(hcmdirectgrant.RevokedAtIsNil(),
		hcmdirectgrant.ItemIDIn("per.exit", "per.exit_approve", "per.exit_replace", "per.verify_exit_replacement"), hcmdirectgrant.BindingIDNEQ(a.row.OwnerBindingID)).AllX(ctx)
	for _, r := range rows {
		revoke := directRequest(t, a.fixture, r.UserID, "REVOKE")
		revoke["recordId"], revoke["recordVersion"] = r.ID, r.Version
		directCommit(t, a.fixture, revoke)
		q := directRequest(t, a.fixture, r.UserID, "GRANT")
		q["itemId"], q["dateTo"] = r.ItemID, a.day.AddDate(0, 0, 6).Format(time.DateOnly)
		grantDocument(t, directApproval(t, a.fixture, q))
		directCommit(t, a.fixture, q)
	}
}

// assertReplacementDate0054 预览应展示本次认可的现行日期，不得同时展示原受理的过期日期。
func assertReplacementDate0054(t *testing.T, a *closing0017, f *fixture, action string) {
	t.Helper()
	preview := f.call(t, approvalPath+"preview", entryAction(a.ready, action), 200)
	expected := a.day.AddDate(0, 0, 4).Format(time.DateOnly)
	if preview["assignmentLast"] != a.day.AddDate(0, 0, 3).Format(time.DateOnly) || preview["effectiveOn"] != expected ||
		preview["data"].(object)["arrivalDate"] != expected {
		t.Fatal("改期后仍展示旧生效日", action)
	}
}
