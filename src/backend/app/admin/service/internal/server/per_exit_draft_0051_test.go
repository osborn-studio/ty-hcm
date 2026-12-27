// 从未登记过离职的真实工作，通过正式建稿、提交、独立审批、专用确认履行一次离职。
package server_test

import (
	"testing"

	"go-wind-admin/app/admin/service/internal/data/ent/hcmperdocket"
	"go-wind-admin/pkg/entgo/viewer"
)

// TestPER0051FromDraft 沿用历史工作样本，从未登记离职开始，离职登记、提交人及投递意图均由正式入口生成。
func TestPER0051FromDraft(t *testing.T) {
	a := issueEnv50(t)
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	if db.HcmPerDocket.Query().ExistX(ctx) || db.HcmPerExitCurrent.Query().ExistX(ctx) || db.HcmPerHandoff.Query().ExistX(ctx) {
		t.Fatal("离职登记或交接非空")
	}
	draft := a.reader.call(t, issuePath50, a.issueInput50(t), 200)
	doc := db.HcmPerDocket.Query().Where(hcmperdocket.Kind("EXIT")).OnlyX(ctx)
	sent := approvalConfirm(t, a.reader, approvalAction(draft, "SUBMIT"))
	if db.HcmPerDelivery.Query().ExistX(ctx) {
		t.Fatal("未批准已登记停权")
	}
	// 原提交人和正式审批直接关联原件。
	ready := approvalConfirm(t, a.checker, approvalAction(sent, "APPROVE"))
	cut := db.HcmPerExitCurrent.Query().OnlyX(ctx)
	if cut.RevisionID != doc.RevisionID || cut.SubmitBindingID != doc.OwnerBindingID || cut.State != "PENDING" {
		t.Fatal("未沿用实际送审登记")
	}
	a.confirmDraft51(t, ready)
}

// confirmDraft51 实际回执之前拒绝，回执之后核各项写入。
func (a *closing0017) confirmDraft51(t *testing.T, ready object) {
	t.Helper()
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	a.officer.call(t, approvalPath+"preview", entryAction(ready, "CONFIRM_EXIT"), 409)
	a.actualCut51(t)
	q := entryAction(ready, "CONFIRM_EXIT")
	approvalConfirm(t, a.officer, q)
	a.officer.call(t, approvalPath+"change", q, 200)
	a.assertConfirmed51(t)
	a.exitNumber0030(t, db.HcmPerEmployment.Query().OnlyX(ctx))
}
