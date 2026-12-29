// 同一原单在待办、已办和受阻页的动作须随资格和处置结果更新。
package server_test

import (
	"testing"

	"github.com/stretchr/testify/require"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmdirectgrant"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmpersonbinding"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmrevision"
	"go-wind-admin/pkg/entgo/viewer"
)

// deskCase63 只按原单号核对，不能用同一账号的其他待办替代。
func deskCase63(t *testing.T, f *fixture, tab string, ref object) object {
	t.Helper()
	page := f.call(t, approvalPath+"desk", object{"tab": tab}, 200)
	items, _ := page["items"].([]any)
	for _, raw := range items {
		row := raw.(object)
		if row["caseId"] == ref["caseId"] {
			require.Equal(t, "PER", row["business"])
			return row
		}
	}
	return nil
}

// TestPER0063MoveDesk 转正批准后发生锁期，执行受阻只能由独立处置人终止。
func TestPER0063MoveDesk(t *testing.T) {
	a := setupTermCatalog(t, deskCatalog63)
	a.publishTerms(t)
	installPool0015(t, a.fixture)
	officer := a.approvalAgent(t, "term_execute", "term_terminate")
	moveVault47(t, a.reader, a.checker, officer)
	// 送审和撤回分别验权。
	sent := a.sentMove44(t, a.moveInput44(t, 0))
	require.Contains(t, deskCase63(t, a.checker, "pending", sent)["actions"], "APPROVE")
	require.NotContains(t, deskCase63(t, a.reader, "mine", sent)["actions"], "WITHDRAW")
	perDirect(t, a.fixture, a.userID, "term_withdraw")
	require.Contains(t, deskCase63(t, a.reader, "mine", sent)["actions"], "WITHDRAW")
	ready := approvalConfirm(t, a.checker, approvalAction(sent, "APPROVE"))
	require.NotNil(t, deskCase63(t, a.checker, "handled", sent))
	checkMoveBlock63(t, a, officer, ready)
}

// deskCatalog63 保留转正权限，单列撤回动作以便在同一原单上核对授权变化。
func deskCatalog63(items []object) []object {
	return moveCatalogAdd(closingItems0017(items), items[0]["objects"].([]object), "term_withdraw", approvalProfile("withdraw", moveFields7("term")))
}

// checkMoveBlock63 锁期后按原批准件办理，受阻事项在终止后移出。
func checkMoveBlock63(t *testing.T, a *termEnv, officer *fixture, ready object) {
	t.Helper()
	// 在实际批准后登记锁期，原审批人不能代为终止。
	r := a.db.Client.HcmRevision.Query().Where(hcmrevision.FormKey("term")).OnlyX(viewer.NewSystemViewerContext(t.Context()))
	c := &closing0017{termEnv: a, row: r}
	c.lock(t)
	b := approvalConfirm(t, officer, entryAction(ready, "BLOCK"))
	row := deskCase63(t, officer, "blocked", ready)
	require.Equal(t, "PER_PERIOD_LOCK", row["issue"])
	// 列表只定位受阻原单，详情重验当前锁定和回避后才能终止。
	require.Equal(t, []any{"VIEW_BLOCKED"}, row["actions"])
	require.Equal(t, []any{"TERMINATE"}, blockedDetail5(t, officer, b)["actions"])
	a.checker.call(t, approvalPath+"preview", endRequest(b), 403)
	require.Equal(t, "TERMINATED", approvalConfirm(t, officer, endRequest(b))["execution"])
	require.Nil(t, deskCase63(t, officer, "blocked", ready))
}

// TestPER0063ExitDesk 离职替代审批无人接续时只退回替代单，原截止保持不变。
func TestPER0063ExitDesk(t *testing.T) {
	a := prepareReplacement0054(t, approvedOriginal0054(t, setupTermCatalog(t, exceptionCatalog0054)))
	verifyOriginal0054(t, a)
	other := exitRecovery63(t, a)
	checkExitReturn63(t, a, other)
}

// exitRecovery63 独立处置人只领取离职恢复与例外退回资格。
func exitRecovery63(t *testing.T, a *closing0017) *fixture {
	t.Helper()
	other := independentOfficer0054(t, a)
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	uid := db.HcmPersonBinding.Query().Where(hcmpersonbinding.PersonKey("m4")).OnlyX(ctx).UserID
	perDirect(t, a.fixture, uid, "exit_recover")
	perDirect(t, a.fixture, uid, "exit_exception_return")
	reasonVault0016(t, other)
	return other
}

// checkExitReturn63 原审批资格消失后，例外退回不重置原截止。
func checkExitReturn63(t *testing.T, a *closing0017, other *fixture) {
	t.Helper()
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	before := a.cutSnapshot0054(t)
	sent := approvalConfirm(t, a.officer, entryAction(a.ready, "EXIT_REPLACE"))
	require.Contains(t, deskCase63(t, a.checker, "pending", sent)["actions"], "APPROVE")
	// 撤销唯一审批人后，原待办消失，处置人从受阻页取回同一单。
	grant := db.HcmDirectGrant.Query().Where(hcmdirectgrant.ItemID("per.exit_approve")).OnlyX(ctx)
	revokeEntry(t, a.fixture, grant.UserID, object{"id": grant.ID, "version": grant.Version})
	require.Nil(t, deskCase63(t, a.checker, "pending", sent))
	blocked := approvalConfirm(t, other, approvalAction(sent, "SUSPEND"))
	require.Equal(t, []any{"EXCEPTION_RETURN"}, deskCase63(t, other, "blocked", sent)["actions"])
	q := approvalAction(blocked, "EXCEPTION_RETURN")
	q["reason"] = "原审批人失权且无人接续"
	approvalConfirm(t, other, q)
	require.Nil(t, deskCase63(t, other, "blocked", sent))
	require.Equal(t, before, a.cutSnapshot0054(t))
}
