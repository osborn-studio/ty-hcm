// 已替代或已恢复的安排仍须以现行工作与当前提交者为准。
package server_test

import (
	"fmt"
	"testing"
	"time"

	"go-wind-admin/app/admin/service/internal/data/ent/hcmperdocket"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperexitcurrent"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmpersonbinding"
	"go-wind-admin/pkg/entgo/viewer"
)

// TestPER0054ReplacedAgain 前一份替代的提交人后来失权，应从最新有效修订再申请。
func TestPER0054ReplacedAgain(t *testing.T) {
	a := verified0054(t)
	sent := approvalConfirm(t, a.officer, entryAction(a.ready, "EXIT_REPLACE"))
	ready := approvalConfirm(t, a.checker, approvalAction(sent, "APPROVE"))
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	first := db.HcmPerExitCurrent.Query().Where(hcmperexitcurrent.ClosedAtIsNil()).OnlyX(ctx)
	next := independentOfficer0054(t, a)
	b := db.HcmPersonBinding.Query().Where(hcmpersonbinding.PersonKey("m4")).OnlyX(ctx)
	perDirect(t, a.fixture, b.UserID, "exit")
	perDirect(t, a.fixture, b.UserID, "exit_replace")
	// 甲已退出，当前只认第一份替代人丙的正式失权。
	db.HcmPersonBinding.UpdateOneID(first.SubmitBindingID).SetEndedAt(time.Now().UTC()).AddVersion(1).ExecX(ctx)
	approvalConfirm(t, a.checker, entryAction(ready, "VERIFY_EXIT_REPLACEMENT"))
	second := approvalConfirm(t, next, entryAction(ready, "EXIT_REPLACE"))
	done := approvalConfirm(t, a.checker, approvalAction(second, "APPROVE"))
	active := db.HcmPerExitCurrent.Query().Where(hcmperexitcurrent.ClosedAtIsNil()).OnlyX(ctx)
	doc := db.HcmPerDocket.Query().Where(hcmperdocket.RevisionID(active.RevisionID)).OnlyX(ctx)
	if fmt.Sprint(active.RevisionID) != done["revisionId"] || active.SubmitBindingID != b.ID || *active.PriorID != first.ID ||
		doc.RootCaseID != a.row.CaseID || *doc.ParentRevisionID != first.RevisionID {
		t.Fatal("未延续最初根单及当前责任链")
	}
}

// TestPER0054WorkEnded 正式工作已具离职事实时，过期的批准和待办不能证明仍须执行。
func TestPER0054WorkEnded(t *testing.T) {
	a := verified0054(t)
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	job := db.HcmPerEmployment.Query().OnlyX(ctx)
	db.HcmPerEmployment.UpdateOne(job).SetExitRef("earlier-exit").AddVersion(1).ExecX(ctx)
	a.checker.call(t, approvalPath+"preview", entryAction(a.ready, "VERIFY_EXIT_REPLACEMENT"), 409)
	a.officer.call(t, approvalPath+"preview", entryAction(a.ready, "EXIT_REPLACE"), 409)
}

// TestPER0054LegacySwitch 后补登记的旧审批不转新池，关旧入口后不得借独立核实发起新申请。
func TestPER0054LegacySwitch(t *testing.T) {
	a := approvedExit0017(t, setupTermCatalog(t, replacementCatalog0054))
	perDirect(t, a.fixture, a.account, "verify_exit_replacement")
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	db.HcmPersonBinding.UpdateOneID(a.row.OwnerBindingID).SetEndedAt(time.Now().UTC()).AddVersion(1).ExecX(ctx)
	cutover18(t, a.approvalEnv)
	out := a.checker.call(t, approvalPath+"preview", entryAction(a.ready, "VERIFY_EXIT_REPLACEMENT"), 409)
	if out["reason"] != "PER_LEGACY_DISABLED" {
		t.Fatal("独立核实绕过旧审批准入")
	}
}
