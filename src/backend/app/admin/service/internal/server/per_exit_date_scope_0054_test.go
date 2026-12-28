// 改期后原授权不能覆盖新的办理日期。
package server_test

import (
	g "go-wind-admin/app/admin/service/internal/data/ent/hcmdirectgrant"
	"go-wind-admin/pkg/entgo/viewer"
	"testing"
	"time"
)

// TestPER0054OldScope 旧日期仍在授权内，但新截止不在，核实不得借用旧范围。
func TestPER0054OldScope(t *testing.T) {
	a := futureReplacement0054(t)
	a.approve52(t, approvalConfirm(t, a.officer, a.change52("RESCHEDULE_EXIT")))
	a.checker.call(t, approvalPath+"preview", entryAction(a.ready, "VERIFY_EXIT_REPLACEMENT"), 403)
}

// TestPER0054NewScope 分开核实、替代和普通离职资格，审批前再分别收窄日期。
func TestPER0054NewScope(t *testing.T) {
	a := futureReplacement0054(t)
	a.approve52(t, approvalConfirm(t, a.officer, a.change52("RESCHEDULE_EXIT")))
	extendExitScope0054(t, a)
	a.grantWindow0054(t, "verify_exit_replacement", true)
	approvalConfirm(t, a.checker, entryAction(a.ready, "VERIFY_EXIT_REPLACEMENT"))
	q := entryAction(a.ready, "EXIT_REPLACE")
	for _, name := range []string{"exit_replace", "exit"} {
		a.grantWindow0054(t, name, false)
		a.officer.call(t, approvalPath+"preview", q, 403)
		a.grantWindow0054(t, name, true)
	}
	// 已经送审也不允许用原日期重新验权。
	sent := approvalConfirm(t, a.officer, q)
	op := approvalAction(sent, "APPROVE")
	a.grantWindow0054(t, "verify_exit_replacement", false)
	a.checker.call(t, approvalPath+"preview", op, 409)
	a.grantWindow0054(t, "verify_exit_replacement", true)
	a.grantWindow0054(t, "exit_replace", false)
	a.checker.call(t, approvalPath+"preview", op, 403)
	a.grantWindow0054(t, "exit_replace", true)
	approvalConfirm(t, a.checker, op)
}

// grantWindow0054 分别收紧到旧日或扩大到新日，保留其他动作授权。
func (a *closing0017) grantWindow0054(t *testing.T, action string, current bool) {
	t.Helper()
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	grant := db.HcmDirectGrant.Query().Where(g.RevokedAtIsNil(), g.ItemID("per."+action), g.BindingIDNEQ(a.row.OwnerBindingID)).OnlyX(ctx)
	day := a.day
	if current {
		day = day.AddDate(0, 0, 4)
	}
	db.HcmDirectGrant.UpdateOne(grant).SetDateTo(day).AddVersion(1).ExecX(ctx)
}

// TestPER0054EarlierScope 提前后专用核实、替代和经办权只覆盖新截止，不含旧日。
func TestPER0054EarlierScope(t *testing.T) {
	a := futureReplacement0054(t)
	q := a.change52("RESCHEDULE_EXIT")
	q["exitChange"] = object{"lastDay": a.day.AddDate(0, 0, -2).Format(time.DateOnly)}
	sent := approvalConfirm(t, a.officer, q)
	approvalConfirm(t, a.checker, approvalAction(sent, "APPROVE"))
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	// 一次只缩短仍有效的独立授权，办理日仍在范围内。
	day := a.day.AddDate(0, 0, -1)
	db.HcmDirectGrant.Update().Where(g.ItemIDIn("per.verify_exit_replacement", "per.exit_replace", "per.exit"), g.BindingIDNEQ(a.row.OwnerBindingID)).SetDateTo(day).AddVersion(1).ExecX(ctx)
	approvalConfirm(t, a.checker, entryAction(a.ready, "VERIFY_EXIT_REPLACEMENT"))
	next := approvalConfirm(t, a.officer, entryAction(a.ready, "EXIT_REPLACE"))
	approvalConfirm(t, a.checker, approvalAction(next, "APPROVE"))
}
