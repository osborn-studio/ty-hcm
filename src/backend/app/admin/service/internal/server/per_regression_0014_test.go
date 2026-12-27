// PRD P46 验证异动和离职退撤重开修订后可交接，原受理与重送保持分离。
package server_test

import (
	"testing"

	"github.com/stretchr/testify/require"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmdirectgrant"
	"go-wind-admin/pkg/entgo/viewer"
)

// revisions46 对同一门店分别授予异动、离职的退回、撤回和接手动作。
func revisions46(items []object) []object {
	items = exitClosingItems(items)
	fields := object{"employmentNo": []string{"read"}, "effectiveOn": []string{"read"}, "term": []string{"read"}}
	for _, form := range []string{"term", "exit"} {
		for _, verb := range []string{"return", "withdraw", "takeover"} {
			profile := approvalProfile(verb, fields)
			if verb == "takeover" {
				profile = object{"node": verb, "flow": "confirm", "states": []string{"DRAFT"}, "fields": fields}
			}
			action := form + "_" + verb
			items = append(items, object{"action": action, "id": "per." + action, "name": "办理" + action, "resource": "personnel", "objects": items[0]["objects"], "profile": profile})
		}
	}
	return items
}

// TestPER0014P46Revisions 每个分支重新送审，原经办、接手人和独立审批人来自不同登录。
func TestPER0014P46Revisions(t *testing.T) {
	for form, permission := range map[string]string{"term": "regularize", "exit": "exit"} {
		for _, action := range []string{"RETURN", "WITHDRAW"} {
			t.Run(form+"/"+action, func(t *testing.T) {
				a := setupTermCatalog(t, revisions46)
				next := a.approvalAgent(t, permission, form+"_takeover", form+"_approve")
				reasonVault0016(t, next)
				perDirect(t, a.fixture, a.userID, form+"_withdraw")
				perDirect(t, a.fixture, a.account, form+"_return")
				draft := a.draft22(t, form)
				ctx, db := viewer.NewSystemViewerContext(t.Context()), a.db.Client
				d := docket0015(t, a.approvalEnv, form, db.HcmPerPerson.Query().OnlyX(ctx).PersonKey)
				sent := approvalConfirm(t, a.reader, approvalAction(draft, "SUBMIT"))
				// 原单必须完成真实退回或撤回，不能直接修改数据库中的状态。
				fresh := a.revise46(t, sent, action)
				handover := a.takeDraft46(t, d, fresh, permission)
				a.resubmit46(t, next, d, handover)
			})
		}
	}
}

// revise46 退回必须由审批人写明原因，撤回由经办发起。
func (a *termEnv) revise46(t *testing.T, sent object, action string) object {
	t.Helper()
	q, actor := approvalAction(sent, action), a.reader
	if action == "RETURN" {
		q["reason"], actor = "核实工作日", a.checker
	}
	return approvalConfirm(t, actor, q)
}

// takeDraft46 撤销原经办办理权后再交接，旧批准链和待提交内容保持独立。
func (a *termEnv) takeDraft46(t *testing.T, d *ent.HcmPerDocket, fresh object, permission string) object {
	t.Helper()
	ctx, db := viewer.NewSystemViewerContext(t.Context()), a.db.Client
	old := db.HcmRevision.GetX(ctx, d.RevisionID)
	current := db.HcmPerDocket.GetX(ctx, d.ID)
	require.Equal(t, "SUBMIT", current.Stage)
	require.NotEqual(t, d.RevisionID, current.RevisionID)
	require.Equal(t, d.RevisionID, *db.HcmRevision.GetX(ctx, current.RevisionID).PreviousID)
	// 只撤销办理授权，不撤销提交人账号和其他职责。
	grant := db.HcmDirectGrant.Query().Where(hcmdirectgrant.ItemID("per."+permission), hcmdirectgrant.MembershipID(d.OwnerMember)).OnlyX(ctx)
	q := directRequest(t, a.fixture, float64(grant.UserID), "REVOKE")
	q["recordId"], q["recordVersion"] = grant.ID, grant.Version
	directCommit(t, a.fixture, q)
	target := db.HcmDirectGrant.Query().Where(hcmdirectgrant.ItemID("per." + old.FormKey + "_takeover")).OnlyX(ctx)
	in := approvalAction(fresh, "TAKEOVER")
	in["takeoverMemberId"], in["reason"] = target.MembershipID, "原经办失去范围"
	return in
}

// resubmit46 接手不动原修订、旧稿资料和新稿编号，接手人可重送但不可自批。
func (a *termEnv) resubmit46(t *testing.T, next *fixture, d *ent.HcmPerDocket, in object) {
	t.Helper()
	ctx, db := viewer.NewSystemViewerContext(t.Context()), a.db.Client
	old := db.HcmRevision.GetX(ctx, d.RevisionID)
	before := db.HcmPerDocket.GetX(ctx, d.ID)
	payload := db.HcmRevision.GetX(ctx, before.RevisionID).Payload
	got := approvalConfirm(t, next, in)
	now := db.HcmPerDocket.GetX(ctx, d.ID)
	require.Equal(t, before.RevisionID, now.RevisionID)
	require.Equal(t, before.Form, now.Form)
	require.Equal(t, before.OwnerEpoch+1, now.OwnerEpoch)
	require.Equal(t, payload, db.HcmRevision.GetX(ctx, now.RevisionID).Payload)
	// 旧会话不能重送，新经办无权自批，独立审批人可以打开审批预览。
	a.reader.call(t, approvalPath+"preview", approvalAction(got, "SUBMIT"), 403)
	sent := approvalConfirm(t, next, approvalAction(got, "SUBMIT"))
	next.call(t, approvalPath+"preview", approvalAction(sent, "APPROVE"), 403)
	a.checker.call(t, approvalPath+"preview", approvalAction(sent, "APPROVE"), 200)
	require.Equal(t, old.Snapshot, db.HcmRevision.GetX(ctx, old.ID).Snapshot)
	require.Equal(t, old.AcceptNo, db.HcmRevision.GetX(ctx, old.ID).AcceptNo)
}
