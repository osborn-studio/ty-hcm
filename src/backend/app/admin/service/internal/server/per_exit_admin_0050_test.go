// 末位管理员须先完成真实权限交接，批准时不能沿用送审前的接替快照。
package server_test

import (
	"go-wind-admin/app/admin/service/internal/data/ent/hcmassignment"
	"go-wind-admin/app/admin/service/internal/data/ent/user"
	"go-wind-admin/pkg/entgo/viewer"
	"testing"
)

// TestPER0050Admin 在正式受理和终审两次失去覆盖，补齐后才能登记停权。
func TestPER0050Admin(t *testing.T) {
	a := issueEnv50(t)
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	admin := db.HcmAssignment.Query().Where(hcmassignment.BookID(a.book.ID)).OnlyX(ctx)
	a.exitLink(t, "ASSIGNMENT", admin.ID)
	q := a.issueInput50(t)
	a.reader.call(t, issuePath50, q, 409)
	uid := db.User.Query().Where(user.Username("approval_agent")).OnlyIDX(ctx)
	a.addSuccessor50(t, uid)
	draft := a.reader.call(t, issuePath50, q, 200)
	sent := approvalConfirm(t, a.reader, approvalAction(draft, "SUBMIT"))
	// 送审后收回接替资格，必须重新办理完整覆盖。
	a.call(t, saveAdmin, managerTicket(t, a.fixture, manage(t, a.fixture, "REMOVE", uid)), 200)
	a.checker.call(t, approvalPath+"preview", approvalAction(sent, "APPROVE"), 409)
	if db.HcmPerDelivery.Query().ExistX(ctx) || db.HcmPerExitCurrent.Query().ExistX(ctx) {
		t.Fatal("无替补仍安排停权")
	}
	a.addSuccessor50(t, uid)
	approvalConfirm(t, a.checker, approvalAction(sent, "APPROVE"))
}

// addSuccessor50 通过管理接口交接至原管理授权的最后时刻。
func (a *closing0017) addSuccessor50(t *testing.T, uid uint32) {
	t.Helper()
	add := manage(t, a.fixture, "ADD", uid)
	add["until"] = managerState(t, a.fixture, 0)["gapAt"]
	a.call(t, saveAdmin, managerTicket(t, a.fixture, add), 200)
}
