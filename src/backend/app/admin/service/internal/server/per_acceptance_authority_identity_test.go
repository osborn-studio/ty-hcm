// P17、P25 的同自然人回避与失权重派均通过真实 HTTP 路由复核。
package server_test

import (
	"encoding/json"
	"testing"
	"time"

	"go-wind-admin/app/admin/service/internal/scopeproof"
	"go-wind-admin/pkg/entgo/viewer"
)

// TestPERAcceptanceAuthoritySamePersonExternal 可由外部进程复验第二账号及代理自审拒绝。
func TestPERAcceptanceAuthoritySamePersonExternal(t *testing.T) {
	t.Run("第二账号", func(t *testing.T) {
		a := approvalSetup(t)
		alias := authorityAccount(t, a, "authority_alias", "approve")
		out := a.submitApproval(t)
		alias.call(t, approvalPath+"preview", approvalAction(out, "APPROVE"), 403)
		authorityPending(t, a)
	})
	// 有效委托同样不能把第二账号变成合法的自审人。
	t.Run("代理自审", func(t *testing.T) {
		a := approvalSetup(t)
		out := a.submitApproval(t)
		alias := authorityAccount(t, a, "authority_delegate", "approve")
		authorityDelegate(t, a, alias)
		alias.call(t, approvalPath+"preview", approvalAction(out, "APPROVE"), 403)
		authorityPending(t, a)
	})
}

// authorityAccount 通过企业编辑器建立同一自然人的另一个真实账号。
func authorityAccount(t *testing.T, a *approvalEnv, name string, permissions ...string) *fixture {
	t.Helper()
	in := editorInput(t, a.fixture)
	data := in["directory"].(object)["data"].(object)
	data["username"], in["personKey"] = name, "m1"
	a.call(t, editorPath+"/preview", in, 200)
	id := a.call(t, editorPath+"/apply", in, 200)["id"]
	// 每项审批能力都独立直授，不复用管理员身份。
	for _, action := range permissions {
		perDirect(t, a.fixture, id, action)
	}
	login := object{"username": name, "password": data["password"], "grant_type": "password"}
	return perLoginHTTP(t, a.fixture, login)
}

// authorityDelegate 登记独立审批人给第二账号的受控有效委托。
func authorityDelegate(t *testing.T, a *approvalEnv, alias *fixture) {
	t.Helper()
	principal, delegate := authorityParties(t, a, alias)
	raw, err := json.Marshal([]string{"a"})
	ensure(t, err)
	// 委托仅覆盖 PER 审批节点和本店范围，有效期包围当前时刻。
	now := time.Now()
	a.db.Client.HcmDelegation.Create().SetTenantID(1).SetBookID(a.book.ID).
		SetPrincipalMemberID(int64(principal.MembershipID)).SetPrincipalBindingID(principal.BindingID).
		SetDelegateMemberID(int64(delegate.MembershipID)).SetDelegateBindingID(delegate.BindingID).
		SetBusinessCode("PER").SetNodeCode("approve").SetScopeSpec(raw).SetSourceKey("authority-test").
		SetSourceVersion("1").SetApprovedRef("authority-delegation").SetValidFrom(now.Add(-time.Hour)).
		SetValidUntil(now.Add(time.Hour)).SaveX(viewer.NewSystemViewerContext(t.Context()))
}

// authorityParties 一次加载团队成员并定位原审批人及本次第二账号。
func authorityParties(t *testing.T, a *approvalEnv, alias *fixture) (*scopeproof.Colleague, *scopeproof.Colleague) {
	t.Helper()
	now := time.Now()
	key := scopeproof.Key{TenantID: 1, BookID: a.book.ID, UserID: 1, MembershipID: 1, Epoch: 1, At: now}
	team, err := scopeproof.TeamAt(t.Context(), a.db.Client, key)
	ensure(t, err)
	want := uint32(alias.call(t, "me", nil, 200)["id"].(float64))
	principal := authorityParty(team, "m2", 0)
	delegate := authorityParty(team, "", want)
	// 两个身份都必须来自同一有效团队快照。
	if principal == nil || delegate == nil {
		t.Fatal("缺少原审批人或第二账号")
	}
	return principal, delegate
}

// authorityParty 只在已加载的团队中匹配人员键或账号。
func authorityParty(team scopeproof.Team, person string, user uint32) *scopeproof.Colleague {
	for _, member := range team.Members {
		if person != "" && member.Person == person || user != 0 && member.UserID == user {
			return member
		}
	}
	return nil
}

// authorityPending 拒绝自审后原待办保持不变且没有执行指令。
func authorityPending(t *testing.T, a *approvalEnv) {
	t.Helper()
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	revision := db.HcmRevision.Query().OnlyX(ctx)
	task := db.HcmTask.Query().OnlyX(ctx)
	seat := db.HcmPerSeat.Query().OnlyX(ctx)
	if revision.ApprovalState != "PENDING" || task.State != "OPEN" || seat.State != "HELD" || db.HcmExecution.Query().CountX(ctx) != 0 {
		t.Fatal("自审拒绝改变了原待办、预占或执行状态")
	}
}

// TestPERAcceptanceAuthorityReassignmentExternal 失权后只能退回并以新修订独立指定审批人。
func TestPERAcceptanceAuthorityReassignmentExternal(t *testing.T) {
	a := approvalSetup(t)
	agent := a.approvalAgent(t, "recover", "exception_return", "approve")
	out := a.submitApproval(t)
	old := pendingAction(t, a.checker, approvalAction(out, "APPROVE"))
	a.revokeApproval(t)
	// 原修订冻结规则时，即使新授权目标也不能覆盖同窗口规则。
	a.call(t, approvalPath+"publish", approvalRule(t, a.matchEnv, object{"mode": "PERSON", "personKey": "m3"}), 409)
	fresh := authorityReviseDesignee(t, a, agent, out)
	start := authorityExpireRule(t, a)
	authorityPublishReplacement(t, a, start)
	sent := approvalConfirm(t, a.reader, approvalAction(fresh, "SUBMIT"))
	agent.call(t, approvalPath+"change", old, 409)
	a.checker.call(t, approvalPath+"preview", approvalAction(sent, "APPROVE"), 403)
	approved := approvalConfirm(t, agent, approvalAction(sent, "APPROVE"))
	authorityReassigned(t, a, sent, approved)
}

// authorityReviseDesignee 原审批人失权后走异常退回并建立下一修订。
func authorityReviseDesignee(t *testing.T, a *approvalEnv, agent *fixture, out object) object {
	t.Helper()
	blocked := approvalConfirm(t, agent, approvalAction(out, "SUSPEND"))
	q := approvalAction(blocked, "EXCEPTION_RETURN")
	q["reason"] = "原指定人失权，下一修订重新指定"
	returned := approvalConfirm(t, agent, q)
	a.released(t, "RETURNED")
	return approvalConfirm(t, a.reader, approvalAction(returned, "REVISE"))
}

// authorityExpireRule 仅推进受控规则的有效期，不写任何单据最终状态。
func authorityExpireRule(t *testing.T, a *approvalEnv) time.Time {
	t.Helper()
	ctx := viewer.NewSystemViewerContext(t.Context())
	rule := a.db.Client.HcmFlowRule.Query().OnlyX(ctx)
	end := time.Now().Add(-time.Minute).Truncate(time.Second)
	rule.Update().SetValidUntil(end).ExecX(ctx)
	return end
}

// authorityPublishReplacement 在旧窗口结束后通过真实发布路由指定新人。
func authorityPublishReplacement(t *testing.T, a *approvalEnv, start time.Time) {
	t.Helper()
	q := approvalRule(t, a.matchEnv, object{"mode": "PERSON", "personKey": "m3"})
	q["change"].(object)["rule"].(object)["from"] = start.Format(time.RFC3339)
	a.call(t, approvalPath+"publish", q, 200)
}

// authorityReassigned 新指定人只能审批新修订，旧审批人不能继续办理。
func authorityReassigned(t *testing.T, a *approvalEnv, sent, approved object) {
	t.Helper()
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	if sent["state"] != "PENDING" || sent["revisionNo"] != "2" || approved["state"] != "APPROVED" || approved["execution"] != "READY" {
		t.Fatal("重新指定没有经过新修订的独立审批")
	}
	// 两版规则与两版修订均保留，终审只产生一条新执行指令。
	if db.HcmFlowRule.Query().CountX(ctx) != 2 || db.HcmRevision.Query().CountX(ctx) != 2 || db.HcmExecution.Query().CountX(ctx) != 1 {
		t.Fatal("重新指定覆盖旧规则、旧修订或重复执行")
	}
}
