// 首次提交和批准以当下真实的锁期为准。
package server_test

import (
	"go-wind-admin/app/admin/service/internal/data/ent/hcmrevision"
	"go-wind-admin/pkg/entgo/viewer"
	"testing"
)

// draftExit0050 先取得受控来源，后插入核准的期间锁。
func draftExit0050(t *testing.T) (*closing0017, object) {
	t.Helper()
	a := exitSetup(t)
	a.call(t, exitPath+"publish", approvalRule(t, a.matchEnv, object{"mode": "PERSON", "personKey": "m2"}), 200)
	draft := a.reader.call(t, exitPath+"create", a.exitSource(t, exitList()), 200)
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	return &closing0017{termEnv: a, row: db.HcmRevision.Query().Where(hcmrevision.FormKey("exit")).OnlyX(ctx)}, draft
}

// TestPER0050LiveLocks 末日的锁拦送审，未来锁拦已预览的批准。
func TestPER0050LiveLocks(t *testing.T) {
	for _, stage := range []string{"SUBMIT", "APPROVE"} {
		t.Run(stage, func(t *testing.T) {
			a, draft := draftExit0050(t)
			who, offset := a.reader, -1
			if stage == "APPROVE" {
				draft = approvalConfirm(t, a.reader, approvalAction(draft, "SUBMIT"))
				a.registerAs(t, "EXIT")
				who, offset = a.checker, 14
			}
			q := pendingAction(t, who, approvalAction(draft, stage))
			a.lockBusiness(t, "EXIT", a.day.AddDate(0, 0, offset))
			who.call(t, approvalPath+"change", q, 409)
			// 不得遗留待停权记录。
			db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
			if db.HcmPerExitCurrent.Query().ExistX(ctx) || db.HcmPerDelivery.Query().ExistX(ctx) {
				t.Fatal("锁期仍登记离职")
			}
		})
	}
}
