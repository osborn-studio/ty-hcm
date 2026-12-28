// 核实、替代、退撤及终审从真实预览和确认接口进入，独立库回读。
package server_test

import (
	"encoding/json"
	"testing"
	"time"

	"go-wind-admin/app/admin/service/internal/data/ent/hcmdirectgrant"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperevidence"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperinvolvement"
	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/pkg/entgo/viewer"
)

// replacementCatalog0054 独立核实和申请分别授权，离职本身不能暗含这两个动作。
func replacementCatalog0054(items []object) []object {
	items = policyActions11(exitClosingItems(items))
	return addReplacementReturn0054(items)
}

// addReplacementItems0054 为多套离职夹具提供独立核实和替代动作，不自动授权。
func addReplacementItems0054(items []object) []object {
	fields := object{"employmentNo": []string{"read"}, "effectiveOn": []string{"read"}, "term": []string{"read"}}
	for _, action := range []string{"verify_exit_replacement", "exit_replace"} {
		profile := object{"node": "execute", "flow": "confirm", "fields": fields, "states": []string{"READY", "BLOCKED"}}
		items = append(items, object{"id": "per." + action, "resource": "personnel", "action": action, "name": "替代" + action, "objects": items[0]["objects"], "profile": profile})
	}
	return items
}

// addReplacementReturn0054 退撤单独授权，不能由独立核实权限推出。
func addReplacementReturn0054(items []object) []object {
	fields := object{"employmentNo": []string{"read"}, "effectiveOn": []string{"read"}, "term": []string{"read"}}
	for _, name := range []string{"return", "withdraw"} {
		items = append(items, object{"id": "per.exit_" + name, "resource": "personnel", "action": "exit_" + name, "name": "离职" + name, "objects": items[0]["objects"], "profile": approvalProfile(name, fields)})
	}
	return items
}

// original0054 在提交前登记真实原单和工作主体，使用既有审批池约束。
func original0054(t *testing.T) *closing0017 {
	t.Helper()
	return approvedOriginal0054(t, setupTermCatalog(t, replacementCatalog0054))
}

// approvedOriginal0054 保留实际来源和关联工作，允许在批准前准备员工的直授。
func approvedOriginal0054(t *testing.T, a *termEnv) *closing0017 {
	t.Helper()
	originalUse0033(t, a)
	officer := a.approvalAgent(t, "exit_execute", "exit_terminate")
	reasonVault0016(t, officer)
	reasonVault0016(t, a.checker)
	perDirect(t, a.fixture, a.userID, "exit")
	perDirect(t, a.fixture, a.account, "exit_approve")
	a.allowPeriod(t, "", "")
	publishExitRule54(t, a)
	// 在真实目标工作上创建并登记离职。
	draft := a.reader.call(t, exitPath+"create", a.exitSource(t, exitList()), 200)
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	p := db.HcmPerPerson.Query().OnlyX(ctx)
	d := docket0015(t, a.approvalEnv, "exit", p.PersonKey)
	legacyExitInventory(t, a.fixture)
	db.HcmPerDocket.UpdateOneID(d.ID).SetPersonID(p.ID).AddVersion(1).ExecX(ctx)
	sent := approvalConfirm(t, a.reader, approvalAction(draft, "SUBMIT"))
	ready := approvalConfirm(t, a.checker, approvalAction(sent, "APPROVE"))
	return &closing0017{termEnv: a, officer: officer, row: db.HcmRevision.GetX(ctx, d.RevisionID), ready: ready}
}

// publishExitRule54 切换后新离职另单须有双人核准政策规则，按新入口发布当日规则。
func publishExitRule54(t *testing.T, a *termEnv) {
	t.Helper()
	perDirect(t, a.fixture, a.userID, per.ConfigLoad)
	perDirect(t, a.fixture, a.account, per.ConfigConfirm)
	rule := a.routeConfig11(t, "exit", routeSteps11(""))
	var spec object
	ensure(t, json.Unmarshal(rule.Draft.Spec, &spec))
	spec["formKey"], spec["basis"] = "exit", "exit-proof"
	raw, err := json.Marshal(spec)
	ensure(t, err)
	rule.Draft.From, rule.Draft.Spec = a.day.Format(time.DateOnly), raw
	a.confirmDraft11(t, configActor11(t, a.reader), configActor11(t, a.checker), rule)
}

// replacementEnv0054 甲提交离职，乙批准并另有独立核实资格，丙只有独立申请资格。
func replacementEnv0054(t *testing.T) *closing0017 {
	t.Helper()
	return prepareReplacement0054(t, original0054(t))
}

// prepareReplacement0054 核实和退撤的授权均在原件生效后独立取得。
func prepareReplacement0054(t *testing.T, a *closing0017) *closing0017 {
	t.Helper()
	perDirect(t, a.fixture, a.account, "verify_exit_replacement")
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	agent := db.HcmDirectGrant.Query().Where(hcmdirectgrant.ItemID("per.exit_execute")).OnlyX(ctx)
	perDirect(t, a.fixture, agent.UserID, "exit_replace")
	perDirect(t, a.fixture, agent.UserID, "exit_withdraw")
	perDirect(t, a.fixture, a.account, "exit_return")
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

// verified0054 原绑定正式结束后独立核实，待替代 HR 同时具备离职权。
func verified0054(t *testing.T) *closing0017 {
	t.Helper()
	return verifyOriginal0054(t, replacementEnv0054(t))
}

// verifyOriginal0054 由非原经办和非申请人在真实原件上核实。
func verifyOriginal0054(t *testing.T, a *closing0017) *closing0017 {
	t.Helper()
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	agent := db.HcmDirectGrant.Query().Where(hcmdirectgrant.ItemID("per.exit_execute")).OnlyX(ctx)
	perDirect(t, a.fixture, agent.UserID, "exit")
	db.HcmPersonBinding.UpdateOneID(a.row.OwnerBindingID).SetEndedAt(time.Now().UTC()).AddVersion(1).ExecX(ctx)
	a.officer.call(t, approvalPath+"preview", entryAction(a.ready, "EXIT_REPLACE"), 409)
	approvalConfirm(t, a.checker, entryAction(a.ready, "VERIFY_EXIT_REPLACEMENT"))
	return a
}

// TestPER0054SubmitHTTP 只能基于当前证据另单送审，重复命令只回读原申请。
func TestPER0054SubmitHTTP(t *testing.T) {
	a := verified0054(t)
	q := entryAction(a.ready, "EXIT_REPLACE")
	a.checker.call(t, approvalPath+"preview", q, 403)
	sent := approvalConfirm(t, a.officer, q)
	replay := a.officer.call(t, approvalPath+"change", q, 200)
	if sent["caseId"] == a.ready["caseId"] || sent["caseId"] != replay["caseId"] || sent["state"] != "PENDING" || sent["effectiveOn"] != a.ready["effectiveOn"] {
		t.Fatal("应按原日另单送审且只受理一次")
	}
	a.officer.call(t, approvalPath+"preview", entryAction(a.ready, "EXIT_REPLACE"), 409)
	ctx := viewer.NewSystemViewerContext(t.Context())
	if a.db.Client.HcmPerExitCurrent.Query().OnlyX(ctx).RevisionID != a.row.ID {
		t.Fatal("送审不能替换当前离职安排")
	}
}
