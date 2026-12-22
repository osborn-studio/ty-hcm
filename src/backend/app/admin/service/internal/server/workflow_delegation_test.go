package server_test

import (
	"encoding/json"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/scopeproof"
	"go-wind-admin/pkg/entgo/viewer"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// workDelegate 在单测自己的核准目录副本中加入第三人，并通过原有入口开通、授权、登录。
func workDelegate(t *testing.T, p *workPair) *fixture {
	t.Helper()
	const key = "PLAT_VERIFIED_PEOPLE_FILE"
	// 复制本次核准目录，保留其他账套和人员的测试边界。
	data, err := os.ReadFile(os.Getenv(key))
	ensure(t, err)
	var rows []object
	ensure(t, json.Unmarshal(data, &rows))
	rows = append(rows, object{"tenantId": 1, "bookId": "1", "personKey": "m3", "name": "独立代理", "evidenceRef": "m3-work"})
	data, err = json.Marshal(rows)
	ensure(t, err)
	path := filepath.Join(t.TempDir(), "delegates.json")
	ensure(t, os.WriteFile(path, data, 0600))
	t.Setenv(key, path)
	// 仅向代理账号授予审批与退回。
	_, agent := workAccount(t, p.orgFixture, "m3", "approve", "return")
	return agent
}

// workDelegatePair 按当前人员键取出应办人和代理人的实际关联。
func workDelegatePair(t *testing.T, p *workPair) (*scopeproof.Colleague, *scopeproof.Colleague) {
	t.Helper()
	now := time.Now()
	k := scopeproof.Key{TenantID: 1, BookID: 1, UserID: 1, MembershipID: 1, Epoch: 1, At: now}
	team, err := scopeproof.TeamAt(t.Context(), p.db.Client, k)
	ensure(t, err)
	members := map[string]*scopeproof.Colleague{}
	// 人员名可能相同，按稳定键匹配。
	for _, m := range team.Members {
		members[m.Person] = m
	}
	a, b := members["m2"], members["m3"]
	// 关联缺失时不能拼装委托。
	if a == nil || b == nil {
		t.Fatal("缺少独立的应办人或代理人")
	}
	return a, b
}

// workDelegation 按当前成员和绑定标识构造本次测试独立的核准委托。
func workDelegation(t *testing.T, p *workPair, scope string) *ent.HcmDelegation {
	t.Helper()
	now := time.Now()
	a, b := workDelegatePair(t, p)
	spec, err := json.Marshal([]string{scope})
	ensure(t, err)
	// 锁定组织新增、批准节点和双方现行绑定。
	return p.db.Client.HcmDelegation.Create().SetTenantID(1).SetBookID(1).
		SetPrincipalMemberID(int64(a.MembershipID)).SetPrincipalBindingID(a.BindingID).
		SetDelegateMemberID(int64(b.MembershipID)).SetDelegateBindingID(b.BindingID).
		SetBusinessCode("CREATE").SetNodeCode("approve").SetScopeSpec(spec).
		SetSourceKey("qa-c18").SetSourceVersion("v1").SetApprovedRef("synthetic-c18").
		SetValidFrom(now.Add(-time.Hour)).SetValidUntil(now.Add(time.Hour)).SaveX(viewer.NewSystemViewerContext(t.Context()))
}

// TestWorkflowDelegated 核对委托待办唯一性、处理结果和留痕。
func TestWorkflowDelegated(t *testing.T) {
	p := workSetup(t)
	principal := p.checker
	p.checker = workDelegate(t, p)
	d := workDelegation(t, p, "brand")
	r := p.submit(t)
	// 应办人保留审计权，不能同时领取本单。
	if principal.call(t, workflowRoot+"desk", nil, 200)["pending"] != "0" {
		t.Fatal("应办人仍有重复待办")
	}
	p.approve(t, r)
	task := p.db.Client.HcmTask.Query().OnlyX(viewer.NewSystemViewerContext(t.Context()))
	// 核对持久化任务中的原应办人、代理人及委托依据。
	if task.State != "APPROVED" || task.DelegationID == nil || *task.DelegationID != d.ID ||
		task.PrincipalMemberID == nil || *task.PrincipalMemberID != d.PrincipalMemberID ||
		task.AssigneeMemberID == nil || *task.AssigneeMemberID != d.DelegateMemberID ||
		task.AssigneeBindingID == nil || *task.AssigneeBindingID != d.DelegateBindingID {
		t.Fatal("委托审批记录与实际委托不符")
	}
}

// TestWorkflowDelegationScope 其他对象的委托不能接收本单，也不能读取详情。
func TestWorkflowDelegationScope(t *testing.T) {
	p := workSetup(t)
	agent := workDelegate(t, p)
	workDelegation(t, p, "other")
	r := p.submit(t)
	// 核对代理工作台与原单的当前办理权。
	if agent.call(t, workflowRoot+"desk", nil, 200)["pending"] != "0" {
		t.Fatal("委托跨范围生效")
	}
	agent.call(t, workflowRoot+"detail?caseId="+r["caseId"].(string), nil, 403)
	p.approve(t, r)
	// 原审批人亲自办理须保持委托引用为空。
	if p.db.Client.HcmTask.Query().OnlyX(viewer.NewSystemViewerContext(t.Context())).DelegationID != nil {
		t.Fatal("其他范围委托被误记")
	}
}

// TestWorkflowDelegationLost 预览与确认之间委托失效，旧页面不可提交。
func TestWorkflowDelegationLost(t *testing.T) {
	t.Run("revoked", func(t *testing.T) { workLoseDelegation(t, true) })
	t.Run("expired", func(t *testing.T) { workLoseDelegation(t, false) })
}

// workLoseDelegation 以隔离库回写模拟外部委托变化，验证失效后必须重新派单。
func workLoseDelegation(t *testing.T, revoke bool) {
	t.Helper()
	p := workSetup(t)
	agent := workDelegate(t, p)
	d := workDelegation(t, p, "brand")
	r := p.submit(t)
	q := workStep(workInspect(t, agent, r), "APPROVE")
	q["proof"] = agent.call(t, workflowRoot+"preview", q, 200)["proof"]
	ctx := viewer.NewSystemViewerContext(t.Context())
	expireWorkDelegation(t, d, revoke)
	agent.call(t, workflowRoot+"change", q, 403)
	// 核对代理工作台与原单的当前办理权。
	if agent.call(t, workflowRoot+"desk", nil, 200)["pending"] != "0" || p.db.Client.HcmExecution.Query().CountX(ctx) != 0 || p.db.Client.HcmTask.Query().OnlyX(ctx).State != "OPEN" {
		t.Fatal("失效代理仍有待办或已经产生办理结果")
	}
	// 由独立恢复操作关闭旧代次后重新分派。
	workConfirm(t, p.checker, workStep(workInspect(t, p.checker, r), "SUSPEND"))
	workConfirm(t, p.checker, workStep(workInspect(t, p.checker, r), "REASSIGN"))
	p.approve(t, r)
}

// expireWorkDelegation 独立模拟核准来源撤回或到期。
func expireWorkDelegation(t *testing.T, d *ent.HcmDelegation, revoke bool) {
	t.Helper()
	ctx := viewer.NewSystemViewerContext(t.Context())
	past := time.Now().Add(-time.Second)
	// 分别验证撤回时刻和有效区间截止。
	if revoke {
		d.Update().SetRevokedAt(past).ExecX(ctx)
	} else {
		d.Update().SetValidUntil(past).ExecX(ctx)
	}
}
