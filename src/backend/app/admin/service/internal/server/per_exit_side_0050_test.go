// 正式跨店离职从实际派发的兼岗和支援开始，委托来源双方都要覆盖受影响门店。
package server_test

import (
	"testing"

	g "go-wind-admin/app/admin/service/internal/data/ent/hcmdirectgrant"
	s "go-wind-admin/app/admin/service/internal/data/ent/hcmpersegment"
	b "go-wind-admin/app/admin/service/internal/data/ent/hcmpersonbinding"
	"go-wind-admin/pkg/entgo/viewer"
)

// TestPER0050SideApproval 双方有全范围才能代批。确认按原排他止日与新截止较早者回写。
func TestPER0050SideApproval(t *testing.T) {
	for _, kind := range []string{"SECONDMENT", "PART_TIME"} {
		t.Run(kind, func(t *testing.T) {
			a := additionalExit0050(t, kind)
			c := a.delegatedIssue50(t)
			draft := a.reader.call(t, issuePath50, c.issueInput50(t), 200)
			sent := approvalConfirm(t, a.reader, approvalAction(draft, "SUBMIT"))
			ready := c.approveSide50(t, sent)
			a.checkOriginal0050(t, kind)
			c.actualCut51(t)
			approvalConfirm(t, a.reader, entryAction(ready, "CONFIRM_EXIT"))
			// 真实副段在确认时缩短，不能按主岗更新结果推断。
			row := a.db.Client.HcmPerSegment.Query().Where(s.Kind(kind)).OnlyX(viewer.NewSystemViewerContext(t.Context()))
			if row.ValidUntil == nil || !row.ValidUntil.Equal(a.day) {
				t.Fatal("副段未按截止结束")
			}
		})
	}
}

// delegatedIssue50 原店受托审批与委托审批人各自直接获两店授权。
func (a *transferEnv) delegatedIssue50(t *testing.T) *closing0017 {
	t.Helper()
	originalUse0033(t, a.termEnv)
	officer := a.approvalAgent(t, "approve")
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	agent := db.HcmPersonBinding.Query().Where(b.PersonKey("m3")).OnlyX(ctx)
	for _, store := range []string{"a", "b"} {
		a.exitStoreGrant(t, a.userID, "exit", store)
		a.exitStoreGrant(t, a.userID, "confirm_exit", store)
		a.exitStoreGrant(t, a.account, "exit_approve", store)
		a.exitStoreGrant(t, agent.UserID, "exit_approve", store)
	}
	// 使用实际委托关系进入候选池。
	a.exitDelegate(t)
	a.call(t, exitPath+"publish", approvalRule(t, a.matchEnv, object{"mode": "PERSON", "personKey": "m2"}), 200)
	installPool0015(t, a.fixture)
	legacyExitInventory(t, a.fixture)
	issueVault50(t, a.reader)
	return &closing0017{termEnv: a.termEnv, officer: officer}
}

// approveSide50 先后只撤一方副店的当日覆盖，均应拒绝历史预览和新请求。
func (a *closing0017) approveSide50(t *testing.T, sent object) object {
	t.Helper()
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	rows := db.HcmDirectGrant.Query().Where(g.ItemID("per.exit_approve"), g.ObjectID("b")).AllX(ctx)
	if len(rows) != 2 {
		t.Fatal("缺少独立副店授权")
	}
	for _, row := range rows {
		q := pendingAction(t, a.officer, approvalAction(sent, "APPROVE"))
		row.Update().SetDateFrom(a.day.AddDate(0, 0, 1)).AddVersion(1).ExecX(ctx)
		a.officer.call(t, approvalPath+"preview", approvalAction(sent, "APPROVE"), 403)
		a.officer.call(t, approvalPath+"change", q, 403)
		row.Update().SetDateFrom(a.day.AddDate(0, 0, -1)).AddVersion(1).ExecX(ctx)
	}
	return approvalConfirm(t, a.officer, approvalAction(sent, "APPROVE"))
}

// TestPER0050EarlierEnd 已自然结束的支援不会因离职延长，也无需给经办人无关的副店权限。
func TestPER0050EarlierEnd(t *testing.T) {
	a := additionalExit0050(t, "SECONDMENT")
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	old := db.HcmPerSegment.Query().Where(s.Kind("SECONDMENT")).OnlyX(ctx)
	a.day = old.ValidUntil.AddDate(0, 0, 1)
	a.exitStoreGrant(t, a.userID, "exit", "a")
	a.exitStoreGrant(t, a.userID, "confirm_exit", "a")
	a.exitStoreGrant(t, a.account, "exit_approve", "a")
	a.call(t, exitPath+"publish", approvalRule(t, a.matchEnv, object{"mode": "PERSON", "personKey": "m2"}), 200)
	originalUse0033(t, a.termEnv)
	installPool0015(t, a.fixture)
	legacyExitInventory(t, a.fixture)
	issueVault50(t, a.reader)
	// 原副店止日比主岗实际截止早一日。
	c := &closing0017{termEnv: a.termEnv, officer: a.reader}
	draft := a.reader.call(t, issuePath50, c.issueInput50(t), 200)
	c.completeIssue50(t, draft)
	fresh := db.HcmPerSegment.GetX(ctx, old.ID)
	if fresh.Version != old.Version || fresh.ValidUntil == nil || !fresh.ValidUntil.Equal(*old.ValidUntil) {
		t.Fatal("已自然结束的支援被改写")
	}
}
