// 用独立账号和核准委托核对门店范围、代理到期、受阻与重派。
package server_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"

	// 只使用本次随机隔离库。
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/scopeproof"
	"go-wind-admin/pkg/entgo/viewer"
)

// approvalAgent 在本次测试目录中追加独立处置人员。
func (a *approvalEnv) approvalAgent(t *testing.T, permissions ...string) *fixture {
	t.Helper()
	const key = "PLAT_VERIFIED_PEOPLE_FILE"
	raw, err := os.ReadFile(os.Getenv(key))
	ensure(t, err)
	var rows []object
	ensure(t, json.Unmarshal(raw, &rows))
	rows = append(rows, object{"tenantId": 1, "bookId": "1", "personKey": "m3", "name": "人事代理", "evidenceRef": "m3-per"})
	// 独立目录仅在本用例有效。
	raw, err = json.Marshal(rows)
	ensure(t, err)
	path := filepath.Join(t.TempDir(), "per-checkers.json")
	ensure(t, os.WriteFile(path, raw, 0600))
	t.Setenv(key, path)
	return a.loginAgent(t, permissions)
}

// loginAgent 核对身份后只赋予显式列出的动作。
func (a *approvalEnv) loginAgent(t *testing.T, permissions []string) *fixture {
	t.Helper()
	in := editorInput(t, a.fixture)
	data := in["directory"].(object)["data"].(object)
	data["username"], in["personKey"] = "approval_agent", "m3"
	a.call(t, editorPath+"/preview", in, 200)
	id := a.call(t, editorPath+"/apply", in, 200)["id"]
	for _, action := range permissions {
		perDirect(t, a.fixture, id, action)
	}
	login := object{"username": data["username"], "password": data["password"], "grant_type": "password"}
	return perLoginHTTP(t, a.fixture, login)
}

// approveDelegate 锁定双方当前成员和自然人绑定。
func (a *approvalEnv) approveDelegate(t *testing.T, objectID string) *ent.HcmDelegation {
	t.Helper()
	now := time.Now()
	team, err := scopeproof.TeamAt(t.Context(), a.db.Client, scopeproof.Key{TenantID: 1, BookID: 1, UserID: 1, MembershipID: 1, Epoch: 1, At: now})
	ensure(t, err)
	byKey := map[string]*scopeproof.Colleague{}
	for _, m := range team.Members {
		byKey[m.Person] = m
	}
	p, d := byKey["m2"], byKey["m3"]
	if p == nil || d == nil {
		t.Fatal("缺少实办人与应办人")
	}
	// 范围和委托凭据由受控数据提供。
	raw, err := json.Marshal([]string{objectID})
	ensure(t, err)
	return a.db.Client.HcmDelegation.Create().SetTenantID(1).SetBookID(1).SetPrincipalMemberID(int64(p.MembershipID)).
		SetPrincipalBindingID(p.BindingID).SetDelegateMemberID(int64(d.MembershipID)).SetDelegateBindingID(d.BindingID).
		SetBusinessCode("PER").SetNodeCode("approve").SetScopeSpec(raw).SetSourceKey("hr-worker").SetSourceVersion("1").
		SetApprovedRef("per-test").SetValidFrom(now.Add(-time.Hour)).SetValidUntil(now.Add(time.Hour)).SaveX(viewer.NewSystemViewerContext(t.Context()))
}

// TestPERApprovalAgentScope 仅获他店委托不得替代本店应办人。
func TestPERApprovalAgentScope(t *testing.T) {
	a := approvalSetup(t)
	agent := a.approvalAgent(t, "approve")
	a.approveDelegate(t, "b")
	out := a.submitApproval(t)
	q := approvalAction(out, "APPROVE")
	agent.call(t, approvalPath+"preview", q, 403)
	approvalConfirm(t, a.checker, q)
}

// TestPERApprovalRecovery 委托到期拒绝旧预览，只能恢复原规则目标。
func TestPERApprovalRecovery(t *testing.T) {
	a := approvalSetup(t)
	agent := a.approvalAgent(t, "approve", "recover", "exception_return")
	d := a.approveDelegate(t, "a")
	out := a.submitApproval(t)
	old := pendingAction(t, agent, approvalAction(out, "APPROVE"))
	expireWorkDelegation(t, d, false)
	agent.call(t, approvalPath+"change", old, 403)
	blocked := approvalConfirm(t, agent, approvalAction(out, "SUSPEND"))
	// 原应办人仍有资格，不能走例外退回。
	fail := approvalAction(blocked, "EXCEPTION_RETURN")
	fail["reason"] = "请求例外退回"
	agent.call(t, approvalPath+"preview", fail, 403)
	next := approvalConfirm(t, agent, approvalAction(blocked, "REASSIGN"))
	if next["generation"] != float64(2) {
		t.Fatal("没有建立新代次")
	}
	agent.call(t, approvalPath+"change", old, 409)
	approvalConfirm(t, a.checker, approvalAction(next, "APPROVE"))
}

// TestPERApprovalExceptional 原冻结人失权，不能擅自改派另一人。
func TestPERApprovalExceptional(t *testing.T) {
	a := approvalSetup(t)
	agent := a.approvalAgent(t, "recover", "exception_return")
	out := a.submitApproval(t)
	a.revokeApproval(t)
	blocked := approvalConfirm(t, agent, approvalAction(out, "SUSPEND"))
	agent.call(t, approvalPath+"preview", approvalAction(blocked, "REASSIGN"), 409)
	q := approvalAction(blocked, "EXCEPTION_RETURN")
	q["reason"] = "原指定人资格撤销，需重新核定"
	approvalConfirm(t, agent, q)
	a.released(t, "RETURNED")
}
