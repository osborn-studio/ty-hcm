// 核实、替代、退撤及终审从真实预览和确认接口进入，独立库回读。
package server_test

import (
	"go-wind-admin/app/admin/service/internal/data/ent/hcmdirectgrant"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperevidence"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperinvolvement"
	"go-wind-admin/pkg/entgo/viewer"
	"testing"
	"time"
)

// replacementCatalog0054 独立核实和申请分别授权，离职本身不能暗含这两个动作。
func replacementCatalog0054(items []object) []object {
	items = exitClosingItems(items)
	fields := object{"employmentNo": []string{"read"}, "effectiveOn": []string{"read"}, "term": []string{"read"}}
	for _, action := range []string{"verify_exit_replacement", "exit_replace"} {
		profile := object{"node": "execute", "flow": "confirm", "fields": fields, "states": []string{"READY", "BLOCKED"}}
		items = append(items, object{"id": "per." + action, "resource": "personnel", "action": action, "name": "替代" + action, "objects": items[0]["objects"], "profile": profile})
	}
	return items
}

// replacementEnv0054 甲提交离职，乙批准并另有独立核实资格，丙只有独立申请资格。
func replacementEnv0054(t *testing.T) *closing0017 {
	t.Helper()
	a := approvedExit0017(t, setupTermCatalog(t, replacementCatalog0054))
	perDirect(t, a.fixture, a.account, "verify_exit_replacement")
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	agent := db.HcmDirectGrant.Query().Where(hcmdirectgrant.ItemID("per.exit_execute")).OnlyX(ctx)
	perDirect(t, a.fixture, agent.UserID, "exit_replace")
	return a
}

// TestPER0054VerifyHTTP 原人仍有权、只有通用终止权、越权夹带内容和未知动作均不得核实。
func TestPER0054VerifyHTTP(t *testing.T) {
	a := replacementEnv0054(t)
	q := entryAction(a.ready, "VERIFY_EXIT_REPLACEMENT")
	a.officer.call(t, approvalPath+"preview", q, 403)
	a.checker.call(t, approvalPath+"preview", q, 409)
	a.checker.call(t, approvalPath+"preview", entryAction(a.ready, "VERIFY_EXIT_UNKNOWN"), 400)
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	db.HcmPersonBinding.UpdateOneID(a.row.OwnerBindingID).SetEndedAt(time.Now().UTC()).AddVersion(1).ExecX(ctx)
	// 只有原绑定终结的服务器凭据可支持独立核实。
	q["reason"] = "更换员工"
	a.checker.call(t, approvalPath+"preview", q, 400)
	delete(q, "reason")
	approvalConfirm(t, a.checker, q)
	a.checker.call(t, approvalPath+"change", q, 200)
	ev := db.HcmPerEvidence.Query().Where(hcmperevidence.EventKeyHasPrefix("EXIT_VERIFY-")).OnlyX(ctx)
	who := db.HcmPerInvolvement.Query().Where(hcmperinvolvement.RoleCode("REVIEW")).OnlyX(ctx)
	if ev.CommandID != who.CommandID || ev.ActorKey != "m2" || ev.RevisionID != a.row.ID || who.RolePersonKey != "m2" || db.HcmPerExitCurrent.Query().OnlyX(ctx).ClosedAt != nil {
		t.Fatal("核实证据、独立参与身份或在用安排不符")
	}
}
