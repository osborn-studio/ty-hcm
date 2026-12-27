// 审批受阻与跨日替代逐行核对原预留。
package server_test

import (
	"encoding/json"
	"testing"
	"time"

	g "go-wind-admin/app/admin/service/internal/data/ent/hcmdirectgrant"
	b "go-wind-admin/app/admin/service/internal/data/ent/hcmpersonbinding"
	"go-wind-admin/pkg/entgo/viewer"
)

// exceptionCatalog0054 审批恢复和例外退回分别授权，不能借用离职替代或执行权。
func exceptionCatalog0054(rows []object) []object {
	rows = replacementCatalog0054(rows)
	fields := object{"employmentNo": []string{"read"}, "effectiveOn": []string{"read"}, "term": []string{"read"}}
	for _, act := range []string{"recover", "exception_return"} {
		rows = append(rows, object{"id": "per.exit_" + act, "resource": "personnel", "action": "exit_" + act, "name": act, "objects": rows[0]["objects"], "profile": approvalProfile(act, fields)})
	}
	return rows
}

// holdings0054 比较全部原席位、工号、占号、交接及计期行，不取替代审批自身的审计记录。
func (a *closing0017) holdings0054(t *testing.T) string {
	t.Helper()
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	raw, err := json.Marshal([]any{db.HcmPerSeat.Query().AllX(ctx), db.HcmPerStaffUse.Query().AllX(ctx),
		db.HcmPerIdentifier.Query().AllX(ctx), db.HcmPerStaffOwner.Query().AllX(ctx), db.HcmPerHandoff.Query().AllX(ctx), db.HcmPerFollowup.Query().AllX(ctx)})
	ensure(t, err)
	return string(raw)
}

// TestPER0054Exception 唯一审批人被实际撤权后，受阻、例外退回只关闭替代审批。
func TestPER0054Exception(t *testing.T) {
	a := prepareReplacement0054(t, approvedOriginal0054(t, setupTermCatalog(t, exceptionCatalog0054)))
	verifyOriginal0054(t, a)
	other := independentOfficer0054(t, a)
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	uid := db.HcmPersonBinding.Query().Where(b.PersonKey("m4")).OnlyX(ctx).UserID
	perDirect(t, a.fixture, uid, "exit_recover")
	perDirect(t, a.fixture, uid, "exit_exception_return")
	reasonVault0016(t, other)
	before := a.holdings0054(t)
	cutBefore := a.cutSnapshot0054(t)
	sent := approvalConfirm(t, a.officer, entryAction(a.ready, "EXIT_REPLACE"))
	// 例外退回实际产生后继草稿，原截止仍待确认。
	a.exceptionReturn0054(t, other, sent)
	if a.holdings0054(t) != before || a.cutSnapshot0054(t) != cutBefore || db.HcmPerExitCurrent.Query().OnlyX(ctx).ClosedAt != nil {
		t.Fatal("受阻处置误释放原单或改变停权")
	}
}

// cutSnapshot0054 冻结当前投递和安排原文，用于核对受阻处置不改变停权。
func (a *closing0017) cutSnapshot0054(t *testing.T) string {
	t.Helper()
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	raw, err := json.Marshal([]any{db.HcmPerDelivery.Query().OnlyX(ctx), db.HcmPerExitCurrent.Query().OnlyX(ctx)})
	ensure(t, err)
	return string(raw)
}

// exceptionReturn0054 不改任务，实际撤销叶子授权后通过受阻入口办理。
func (a *closing0017) exceptionReturn0054(t *testing.T, other *fixture, sent object) {
	t.Helper()
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	grant := db.HcmDirectGrant.Query().Where(g.ItemID("per.exit_approve")).OnlyX(ctx)
	revoke := directRequest(t, a.fixture, grant.UserID, "REVOKE")
	revoke["recordId"], revoke["recordVersion"] = grant.ID, grant.Version
	directCommit(t, a.fixture, revoke)
	blocked := approvalConfirm(t, other, approvalAction(sent, "SUSPEND"))
	q := approvalAction(blocked, "EXCEPTION_RETURN")
	q["reason"] = "审批人撤权后无人接续"
	approvalConfirm(t, other, q)
}

// TestPER0054WholeSlice 跨过原到期零点，原投递只接续一次，全部席位和工号保持不动。
func TestPER0054WholeSlice(t *testing.T) {
	a := slicesExit51(t)
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	agent := db.HcmPersonBinding.Query().Where(b.PersonKey("m3")).OnlyX(ctx)
	perDirect(t, a.fixture, agent.UserID, "exit")
	perDirect(t, a.fixture, agent.UserID, "exit_replace")
	perDirect(t, a.fixture, a.account, "verify_exit_replacement")
	db.HcmPersonBinding.UpdateOneID(a.row.OwnerBindingID).SetEndedAt(time.Now().UTC()).AddVersion(1).ExecX(ctx)
	before := a.holdings0054(t)
	// 先核对多片确实存在，跨截止后再送替代。
	if db.HcmPerSeat.Query().CountX(ctx) != 2 {
		t.Fatal("缺少原编制分片")
	}
	approvalConfirm(t, a.checker, entryAction(a.ready, "VERIFY_EXIT_REPLACEMENT"))
	sent := approvalConfirm(t, a.officer, entryAction(a.ready, "EXIT_REPLACE"))
	approvalConfirm(t, a.checker, approvalAction(sent, "APPROVE"))
	if a.holdings0054(t) != before || db.HcmPerDelivery.Query().CountX(ctx) != 2 {
		t.Fatal("替代不应挪动原占用或重复发指令")
	}
}
