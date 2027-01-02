// P94 在真实转正业务上重放接手、重送和第三人审批。
package server_test

import (
	"context"
	"github.com/stretchr/testify/require"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmdirectgrant"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmexecution"
	"go-wind-admin/pkg/entgo/viewer"
	"testing"
)

// transferTerms94 增设转正原单的接手和执行权限，审批权另授给三个独立账号。
func transferTerms94(items []object) []object {
	items = termReturn0016(items)
	fields := object{"employmentNo": []string{"read"}, "effectiveOn": []string{"read"}, "term": []string{"read"}}
	for node, states := range map[string][]string{"takeover": {"DRAFT"}, "execute": {"READY", "BLOCKED", "CHECKING"}} {
		action := "term_" + node
		profile := object{"fields": fields, "node": node, "flow": "confirm", "states": states}
		items = append(items, object{"id": "per." + action, "resource": "personnel", "action": action, "name": "异动" + node, "objects": items[0]["objects"], "profile": profile})
	}
	return items
}

// TestPER0016P94Term 甲提交后丙退回，甲离职，乙接手重送，丙独立批准，乙确认。
func TestPER0016P94Term(t *testing.T) {
	testTerm94(t, false)
}

// TestPER56MoveTerm 保留原转正单覆盖，另验现行异动列表和候选。
func TestPER56MoveTerm(t *testing.T) {
	testTerm94(t, true)
}

// testTerm94 两类登记共用相同的授权和执行断言。
func testTerm94(t *testing.T, move bool) {
	t.Helper()
	a := setupTermCatalog(t, transferTerms94)
	next := a.approvalAgent(t, "regularize", "term_takeover", "term_execute", "term_approve")
	reasonVault0016(t, next)
	perDirect(t, a.fixture, a.account, "term_return")
	perDirect(t, a.fixture, a.userID, "term_approve")
	a.publishTerms(t)
	// 当前页面把转正登记为 MOVE，仍由原 term 修订确定动作权限。
	if move {
		a.db.Client.HcmPerDocket.Use(moveTerm56)
	}
	draft, d := termDocket0015(t, a)
	sent := approvalConfirm(t, a.reader, approvalAction(draft, "SUBMIT"))
	back := approvalAction(sent, "RETURN")
	back["reason"] = "复核转正日"
	fresh := approvalConfirm(t, a.checker, back)
	// 先验证无故不可接，再以离职记录和失权为依据接手。
	got := a.handover94(t, next, d, fresh)
	a.confirm94(t, next, d, got)
}

// handover94 使用原绑定和已结束的工作事实，不以申请理由代替离职证明。
func (a *termEnv) handover94(t *testing.T, next *fixture, d *ent.HcmPerDocket, fresh object) object {
	t.Helper()
	ctx, db := viewer.NewSystemViewerContext(t.Context()), a.db.Client
	q := approvalAction(fresh, "TAKEOVER")
	grant := db.HcmDirectGrant.Query().Where(hcmdirectgrant.ItemID("per.term_takeover")).OnlyX(ctx)
	q["takeoverMemberId"], q["reason"] = grant.MembershipID, "原经办离职"
	next.call(t, approvalPath+"preview", q, 403)
	// 撤销办理权，留原账号以验证不能冒充审批人。
	g := db.HcmDirectGrant.Query().Where(hcmdirectgrant.ItemID("per.regularize"), hcmdirectgrant.MembershipID(d.OwnerMember)).OnlyX(ctx)
	revoke := directRequest(t, a.fixture, float64(g.UserID), "REVOKE")
	revoke["recordId"], revoke["recordVersion"] = g.ID, g.Version
	directCommit(t, a.fixture, revoke)
	old := db.HcmRevision.GetX(ctx, d.RevisionID)
	person := db.HcmPerPerson.Create().SetTenantID(1).SetOriginBookID(1).SetRevisionID(old.ID).SetPersonKey("m1").
		SetPersonNo("old01").SetDisplayName("原经办").SetProofRef("verified").SetState("ACTIVE").SaveX(ctx)
	sample := &registeredExecution{takeoverSample: &takeoverSample{approvalEnv: a.approvalEnv, before: old}}
	sample.endedJob16(t, person.ID, a.day)
	if d.Kind == "MOVE" {
		checkOfficer56(t, next, "moves")
	}
	return approvalConfirm(t, next, q)
}

// checkOfficer56 异动和离职的接手人从各自列表进入，候选名单须与随后的接手命令一致。
func checkOfficer56(t *testing.T, next *fixture, list string) {
	t.Helper()
	row := pageList1(t, next, list, object{})
	require.Contains(t, row["actions"], "TAKE_OVER")
	request := object{"action": "TAKEOVER", "caseId": row["caseId"], "revisionNo": row["revisionNo"], "expectedVersion": row["version"]}
	reply := next.call(t, approvalPath+"candidates", request, 200)
	require.NotEmpty(t, reply["items"])
}

// confirm94 两任经办都不能批，重送修订和执行发起绑定只能指向接手人。
func (a *termEnv) confirm94(t *testing.T, next *fixture, d *ent.HcmPerDocket, got object) {
	ctx, db := viewer.NewSystemViewerContext(t.Context()), a.db.Client
	a.reader.call(t, approvalPath+"preview", approvalAction(got, "SUBMIT"), 403)
	sent := approvalConfirm(t, next, approvalAction(got, "SUBMIT"))
	for _, f := range []*fixture{a.reader, next} {
		f.call(t, approvalPath+"preview", approvalAction(sent, "APPROVE"), 403)
	}
	approved := approvalConfirm(t, a.checker, approvalAction(sent, "APPROVE"))
	// 查原退回原因、新受理绑定和实际生效结果。
	current := db.HcmPerDocket.GetX(ctx, d.ID)
	require.NotEqual(t, d.OwnerBindingID, current.OwnerBindingID)
	require.Equal(t, "复核转正日", *db.HcmRevision.GetX(ctx, d.RevisionID).DecisionReason)
	require.Equal(t, current.OwnerBindingID, db.HcmExecution.Query().Where(hcmexecution.RevisionID(current.RevisionID)).OnlyX(ctx).InitiatorBindingID)
	// P94 由接手者确认，只有审批由第三人完成。
	result := approvalConfirm(t, next, entryAction(approved, "DISPATCH"))
	require.Equal(t, "APPLIED", result["execution"])
	a.statusAt(t, 0, "REGULAR")
}

// moveTerm56 单例兼容旧审批夹具和现行异动登记类别。
func moveTerm56(next ent.Mutator) ent.Mutator {
	return ent.MutateFunc(func(ctx context.Context, m ent.Mutation) (ent.Value, error) {
		if v, ok := m.(*ent.HcmPerDocketMutation); ok && v.Op().Is(ent.OpCreate) {
			if k, _ := v.Kind(); k == "TERM" {
				v.SetKind("MOVE")
			}
		}
		return next.Mutate(ctx, m)
	})
}
