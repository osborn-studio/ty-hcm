// 当前离职业务日只取生效安排，不复用改期前的冻结日期。
package server_test

import (
	g "go-wind-admin/app/admin/service/internal/data/ent/hcmdirectgrant"
	"go-wind-admin/pkg/entgo/viewer"
	"testing"
)

// TestPER0052EffectivePermit 提前离职后，确认人和提交人的日期范围都仅覆盖新截止。
func TestPER0052EffectivePermit(t *testing.T) {
	a := slicesExit51(t)
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	db.HcmDirectGrant.Update().Where(g.ItemIDIn("per.confirm_exit", "per.exit")).SetDateTo(a.day).AddVersion(1).ExecX(ctx)
	q := entryAction(a.ready, "CONFIRM_EXIT")
	approvalConfirm(t, a.officer, q)
	a.officer.call(t, approvalPath+"change", q, 200)
}

// TestPER0052LatePermit 只覆盖原批准日不得办理延后的现行安排，新授范围应可提出取消。
func TestPER0052LatePermit(t *testing.T) {
	a := futureExit52(t)
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	sent := approvalConfirm(t, a.reader, a.change52("RESCHEDULE_EXIT"))
	a.approve52(t, sent)
	g1 := db.HcmDirectGrant.Query().Where(g.ItemID("per.cancel_exit")).OnlyX(ctx)
	db.HcmDirectGrant.UpdateOne(g1).SetDateTo(a.day).AddVersion(1).ExecX(ctx)
	q := a.change52("CANCEL_EXIT")
	a.reader.call(t, approvalPath+"preview", q, 403)
	day := db.HcmPerExitCurrent.Query().OnlyX(ctx).LastDay.AddDate(0, 0, 1)
	db.HcmDirectGrant.UpdateOne(g1).SetDateTo(day).AddVersion(1).ExecX(ctx)
	approvalConfirm(t, a.reader, q)
}
