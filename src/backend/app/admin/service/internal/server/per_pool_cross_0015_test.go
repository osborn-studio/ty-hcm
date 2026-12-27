// 跨店两步审批使用真实门店、规则、登录、原单和参与记录验证顺序。
package server_test

import (
	"testing"
	"time"

	"go-wind-admin/app/admin/service/internal/data/ent/hcmexecution"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperinvolvement"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmtask"
	"go-wind-admin/app/admin/service/internal/data/ent/user"
	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/pkg/entgo/viewer"
)

// crossItems0015 接收与终审各有独立动作和资料许可。
func crossItems0015(items []object) []object {
	items = transferItems(items)
	stores := items[0]["objects"].([]object)
	fields := object{"employmentNo": []string{"read"}, "effectiveOn": []string{"read"}, "assignment": []string{"read"}}
	profile := object{"fields": fields, "states": []string{"PENDING"}, "flow": "confirm", "node": "receive"}
	return append(items, object{"id": "per.transfer_receive", "resource": "personnel", "action": "transfer_receive",
		"name": "调动接收", "objects": stores, "profile": profile})
}

// crossSetup0015 通过正式发布入口建立同一合格人的接收和终审两步。
func crossSetup0015(t *testing.T) *transferEnv {
	t.Helper()
	x := approvalAt(t, crossItems0015, "4001")
	db, ctx := x.db.Client, viewer.NewSystemViewerContext(t.Context())
	id := db.User.Query().Where(user.Username(x.reader.login["username"].(string))).OnlyIDX(ctx)
	now := time.Now().UTC()
	day := time.Date(now.Year(), now.Month()-1, 16, 0, 0, 0, 0, time.UTC)
	a := &transferEnv{termEnv: &termEnv{x, day, "", id}}
	a.history(t)
	priorRosterSample(t, x, day.AddDate(0, 0, -15))
	a.job = db.HcmPerEmployment.Query().OnlyX(ctx).EmploymentNo
	a.receivingOrg(t)
	(matrixRecord12{4002, "INDEPENDENT", per.InitialFieldMatrix()}).save(t, x)
	a.transferGrant(t, a.userID, "transfer", "a")
	a.transferGrant(t, a.userID, "roster", "a")
	a.grant = a.transferGrant(t, a.userID, "transfer", "b")
	// 同一成员分别取得接收店确认和终审许可，规则中不指定其他步骤。
	for _, store := range []string{"a", "b"} {
		for _, action := range []string{"transfer_receive", "transfer_approve"} {
			a.transferGrant(t, a.account, action, store)
		}
	}
	q := approvalRule(t, a.matchEnv, object{"mode": "PERSON", "personKey": "m2"})
	rule := q["change"].(object)["rule"].(object)
	rule["nodes"] = append(rule["nodes"].([]object), object{"mode": "PERSON", "personKey": "m2"})
	a.call(t, transferPath+"publish", q, 200)
	return a
}

// TestPER0015CrossStore 先接收再终审，同一合格人可依次完成且只有一笔执行。
func TestPER0015CrossStore(t *testing.T) {
	a := crossSetup0015(t)
	a.allowPeriod(t, "", "")
	draft := a.reader.call(t, transferPath+"create", a.source(t, "co1", a.day), 200)
	person := a.db.Client.HcmPerPerson.Query().OnlyX(viewer.NewSystemViewerContext(t.Context()))
	d := docket0015(t, a.approvalEnv, "transfer", person.PersonKey)
	// 登记须覆盖接收门店，资料版与真实门店一起进入送审依据。
	a.db.Client.HcmPerDocket.UpdateOneID(d.ID).SetOtherOrgID(4002).AddVersion(1).SaveX(viewer.NewSystemViewerContext(t.Context()))
	out := approvalConfirm(t, a.reader, approvalAction(draft, "SUBMIT"))
	received := approvalConfirm(t, a.checker, approvalAction(out, "APPROVE"))
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	r := db.HcmRevision.GetX(ctx, d.RevisionID)
	// 第一次同意只完成接收，不得提前终审或创建执行。
	if received["state"] != "PENDING" || r.ApprovalState != "PENDING" || r.CurrentStep == nil || *r.CurrentStep != 2 ||
		db.HcmExecution.Query().Where(hcmexecution.RevisionID(d.RevisionID)).ExistX(ctx) {
		t.Fatal("接收后越步终审或提前建立执行")
	}
	first := db.HcmTask.Query().Where(hcmtask.RevisionID(d.RevisionID), hcmtask.StepNo(1)).OnlyX(ctx)
	second := db.HcmTask.Query().Where(hcmtask.RevisionID(d.RevisionID), hcmtask.StepNo(2)).OnlyX(ctx)
	if first.State != "APPROVED" || second.State != "OPEN" || first.NodeCode != "receive" || second.NodeCode != "approve" {
		t.Fatal("真实任务未按接收、终审顺序推进")
	}
	// 已处理的接收版本不能再次抢办，当前版本才允许终审。
	a.checker.call(t, approvalPath+"preview", approvalAction(out, "APPROVE"), 409)
	approved := approvalConfirm(t, a.checker, approvalAction(received, "APPROVE"))
	if approved["state"] != "APPROVED" || db.HcmExecution.Query().Where(hcmexecution.RevisionID(d.RevisionID)).CountX(ctx) != 1 {
		t.Fatal("终审没有产生唯一执行")
	}
	checkCrossParticipants0015(t, a, d.RevisionID)
}

// checkCrossParticipants0015 两次办理均留真实身份，事件名与参与角色分开。
func checkCrossParticipants0015(t *testing.T, a *transferEnv, revision int64) {
	t.Helper()
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	receive := db.HcmPerInvolvement.Query().Where(hcmperinvolvement.RevisionID(revision), hcmperinvolvement.RoleCode("RECEIVE")).OnlyX(ctx)
	approve := db.HcmPerInvolvement.Query().Where(hcmperinvolvement.RevisionID(revision), hcmperinvolvement.RoleCode("APPROVER")).OnlyX(ctx)
	if receive.BindingID != approve.BindingID || receive.MemberID != approve.MemberID || receive.CommandID == approve.CommandID {
		t.Fatal("接收和终审没有保留同一人的两次独立办理")
	}
}
