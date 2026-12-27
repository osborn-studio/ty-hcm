// 同一规则的不同修订分别冻结。失权重派只能按本修订实际步骤继续。
package server_test

import (
	"testing"

	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmdirectgrant"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmrevision"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmtask"
	"go-wind-admin/app/admin/service/internal/data/ent/user"
	"go-wind-admin/app/admin/service/internal/directory"
	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/app/admin/service/internal/perstore"
	"go-wind-admin/pkg/entgo/viewer"
)

// TestPER0016SameTakeover 只有本店办理权的经办可接手同店换岗，不依赖第二家门店。
func TestPER0016SameTakeover(t *testing.T) {
	a := routeTeam15(t)
	officer := a.approvalAgent(t, "approve")
	reasonVault0016(t, officer)
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	id := db.User.Query().Where(user.Username("approval_agent")).OnlyIDX(ctx)
	a.transferGrant(t, id, "transfer_takeover", "a")
	grant := a.transferGrant(t, a.userID, "transfer", "a")
	a.transferGrant(t, a.account, "transfer", "a")
	draft, d := (storeRoute15{"TRANSFER", true}).register(t, a)
	// 原经办尚有资格时不能抢走草稿。
	next := db.HcmDirectGrant.Query().Where(hcmdirectgrant.ItemID("per.transfer"), hcmdirectgrant.UserID(int64(a.account.(float64)))).OnlyX(ctx)
	q := approvalAction(draft, "TAKEOVER")
	q["takeoverMemberId"], q["reason"] = next.MembershipID, "同店经办范围已撤销"
	officer.call(t, approvalPath+"preview", q, 403)
	a.takeoverMove15(t, officer, q, grant)
	if saved := db.HcmPerDocket.GetX(ctx, d.ID); saved.OtherOrgID != nil || saved.OwnerMember != next.MembershipID || saved.OwnerEpoch != 2 {
		t.Fatal("同店换岗接手错误")
	}
}

// takeoverMove15 真实撤销经办权并按同一身份、同一请求回查接手结果。
func (a *transferEnv) takeoverMove15(t *testing.T, officer *fixture, q, grant object) {
	t.Helper()
	rev := directRequest(t, a.fixture, a.userID, "REVOKE")
	rev["recordId"], rev["recordVersion"] = grant["id"], grant["version"]
	directCommit(t, a.fixture, rev)
	approvalConfirm(t, officer, q)
	officer.call(t, approvalPath+"change", q, 200)
}

// TestPER0016CandidateStores 进行中的跨店单据也把接收店纳入接手核验，同一门店只计一次。
func TestPER0016CandidateStores(t *testing.T) {
	a, _ := readyRoute15(t)
	_, d := (storeRoute15{"TRANSFER", false}).register(t, a)
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	person := db.HcmPerPerson.Query().OnlyIDX(ctx)
	db.HcmPerDocket.UpdateOneID(d.ID).SetPersonID(person).AddVersion(1).ExecX(ctx)
	tx, err := db.Tx(ctx)
	ensure(t, err)
	set := perstore.CandidateScope{Tenant: 1, People: []int64{person}, Day: a.day, InProgress: directory.CandidateDockets(ctx, tx, 1)}
	err = set.Load(ctx, tx)
	ensure(t, tx.Rollback())
	ensure(t, err)
	if len(set.Stores) != 2 || set.Stores[0] != 4001 || set.Stores[1] != 4002 {
		t.Fatal("接手范围未覆盖登记两侧或重复主店")
	}
}

// readyRoute15 以正式签发的两步规则开始受理，接收授权的原号用于模拟撤权。
func readyRoute15(t *testing.T) (*transferEnv, object) {
	t.Helper()
	a := routeTeam15(t)
	grant := a.routeGrants15(t, "transfer")
	a.publish11(t, a.routeConfig11(t, "transfer", routeSteps11("m2")), 0)
	return a, grant
}

// TestPER0015OneRule 同店送审、撤回后在相同门店使用同版规则跨店送审。
func TestPER0015OneRule(t *testing.T) {
	a, _ := readyRoute15(t)
	for _, store := range []string{"a", "b"} {
		a.transferGrant(t, a.userID, "transfer_withdraw", store)
	}
	same := (storeRoute15{"TRANSFER", true}).draft(t, a)
	row := approvalConfirm(t, a.reader, approvalAction(same, "SUBMIT"))
	approvalConfirm(t, a.reader, approvalAction(row, "WITHDRAW"))
	// 第二份来源和岗位独立，并复用原发布版。
	cross := (storeRoute15{"TRANSFER", false}).draft(t, a)
	approvalConfirm(t, a.reader, approvalAction(cross, "SUBMIT"))
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	rows := db.HcmRevision.Query().Where(hcmrevision.FormKey("transfer")).Order(ent.Asc(hcmrevision.FieldID)).AllX(ctx)
	if len(rows) != 2 || rows[0].FlowRuleID == nil || rows[1].FlowRuleID == nil || *rows[0].FlowRuleID != *rows[1].FlowRuleID {
		t.Fatal("同店和跨店没有使用相同审批规则")
	}
	checkFirstTasks15(t, a, rows)
}

// checkFirstTasks15 不能将同店已裁去接收的结果再次用于另一份跨店申请。
func checkFirstTasks15(t *testing.T, a *transferEnv, rows []*ent.HcmRevision) {
	t.Helper()
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	tasks := db.HcmTask.Query().Where(hcmtask.RevisionIDIn(rows[0].ID, rows[1].ID)).Order(ent.Asc(hcmtask.FieldID)).AllX(ctx)
	if len(tasks) != 2 || tasks[0].NodeCode != "approve" || tasks[1].NodeCode != "receive" || tasks[0].StepNo != 1 || tasks[1].StepNo != 1 {
		t.Fatal("同一规则针对两份实际原件的首步不正确")
	}
}

// TestPER0015ReassignReceive 原接收授权失效后，按冻结规则重新验权且只能重派接收步。
func TestPER0015ReassignReceive(t *testing.T) {
	a, grant := readyRoute15(t)
	operator := a.approvalAgent(t, "approve")
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	id := db.User.Query().Where(user.Username("approval_agent")).OnlyIDX(ctx)
	for _, store := range []string{"a", "b"} {
		a.transferGrant(t, id, "transfer_recover", store)
	}
	c := storeRoute15{"TRANSFER", false}
	draft, d := c.register(t, a)
	out := approvalConfirm(t, a.reader, approvalAction(draft, "SUBMIT"))
	// 撤回旧授权，再签一份新来源，原待办不能直接改换依据。
	revokePolicy11(t, a.approvalEnv, grant)
	a.checker.call(t, approvalPath+"preview", approvalAction(out, "APPROVE"), 403)
	a.transferGrant(t, a.account, "transfer_receive", "b")
	next := a.reassignReceive15(t, operator, out, d.RevisionID)
	c.finish(t, a, next, d.RevisionID)
}

// reassignReceive15 独立处置人办理，重派的首步仍须由接收店确认。
func (a *transferEnv) reassignReceive15(t *testing.T, operator *fixture, out object, id int64) object {
	t.Helper()
	q := approvalAction(out, "REASSIGN")
	q["reason"] = "接收授权已重新签发"
	next := approvalConfirm(t, operator, q)
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	tasks := db.HcmTask.Query().Where(hcmtask.RevisionID(id)).Order(ent.Asc(hcmtask.FieldID)).AllX(ctx)
	if len(tasks) != 2 || tasks[0].State == "OPEN" || tasks[1].State != "OPEN" || tasks[1].StepNo != 1 || tasks[1].Generation != 2 ||
		tasks[0].NodeCode != "receive" || tasks[1].NodeCode != "receive" || next["state"] != "PENDING" {
		t.Fatal("接收失权后的新一代越步或旧任务未关闭")
	}
	return next
}

// TestPER0016CompanyTakeover 目标公司缺少资料版时，指派和经办都获权仍不能接手。
func TestPER0016CompanyTakeover(t *testing.T) {
	a, _ := readyRoute15(t)
	a.companyRights15(t, true)
	officer := a.companyOfficer15(t)
	draft, d := a.companyMove15(t)
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	next := db.HcmDirectGrant.Query().Where(hcmdirectgrant.ItemID("per.transfer_approve"), hcmdirectgrant.ObjectID("a")).OnlyX(ctx)
	q := approvalAction(draft, "TAKEOVER")
	q["takeoverMemberId"], q["reason"] = next.MembershipID, "更换经办"
	// 仅撤去原经办的目标公司授权。
	g := db.HcmDirectGrant.Query().Where(hcmdirectgrant.ItemID("per.transfer"), hcmdirectgrant.ObjectID("org-co2"), hcmdirectgrant.MembershipID(d.OwnerMember)).OnlyX(ctx)
	rev := directRequest(t, a.fixture, a.userID, "REVOKE")
	rev["recordId"], rev["recordVersion"] = g.ID, g.Version
	directCommit(t, a.fixture, rev)
	officer.call(t, approvalPath+"preview", q, 403)
	(matrixRecord12{0, "INDEPENDENT", per.InitialFieldMatrix()}).saveFor(t, a.approvalEnv, "co2")
	approvalConfirm(t, officer, q)
}

// companyOfficer15 原单指派人和新经办人分别拥有门店和两家公司同一动作的完整许可。
func (a *transferEnv) companyOfficer15(t *testing.T) *fixture {
	t.Helper()
	officer := a.approvalAgent(t, "approve")
	reasonVault0016(t, officer)
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	id := db.User.Query().Where(user.Username("approval_agent")).OnlyIDX(ctx)
	for _, store := range []string{"a", "org-co1", "org-co2"} {
		a.transferGrant(t, a.account, "transfer", store)
		a.transferGrant(t, id, "transfer_takeover", store)
	}
	return officer
}
