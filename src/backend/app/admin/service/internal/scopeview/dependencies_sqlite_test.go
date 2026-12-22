// 依赖提示只统计当前账套的未结审批、可用规则和仍被在途修订引用的旧规则。
package scopeview

import (
	"fmt"
	"testing"
	"time"

	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/roles"
)

// rule 每个版本允许两个节点引用同一角色。
func (f *fixture) rule(key string, book int64) *ent.HcmFlowRuleCreate {
	nodes := fmt.Sprintf(`[{"roleId":"%d"},{"roleId":%d}]`, f.q.RoleID, f.q.RoleID)
	return f.db.HcmFlowRule.Create().SetTenantID(f.q.TenantID).SetBookID(book).SetRuleKey(key).SetCompanyKey("c").
		SetBusinessCode("schedule").SetFormKey("shift").SetScopeSpec([]byte("{}")).SetNodes([]byte(nodes)).
		SetPublishedBy(1).SetValidFrom(f.q.At.Add(-time.Hour)).SetValidUntil(f.q.At.Add(time.Hour))
}

// pending 以原规则编号冻结一条审批在途修订。
func (f *fixture) pending(rule *ent.HcmFlowRule, book int64) {
	rev := f.db.HcmRevision.Create().SetTenantID(f.q.TenantID).SetBookID(book).SetCaseID(rule.ID).SetRevisionNo(1).
		SetOwnerMemberID(1).SetOwnerBindingID(1).SetFormKey("change").SetFormVersion("1").
		SetPayload([]byte("{}")).SetFlowRuleID(rule.ID).SetCurrentStep(1).SetApprovalState("PENDING").SaveX(f.ctx)
	f.db.HcmTask.Create().SetTenantID(f.q.TenantID).SetBookID(book).SetRevisionID(rev.ID).SetRoleID(f.q.RoleID).
		SetNodeCode("R").SetStepNo(1).SetState("BLOCKED").SetResolution([]byte("{}")).ExecX(f.ctx)
}

// TestScopeViewDependencies 每个版本同一角色只计一次，跨账套的冻结引用和任务不计。
func TestScopeViewDependencies(t *testing.T) {
	f := setup(t)
	book := f.q.BookID
	f.rule("active", book).ExecX(f.ctx)
	f.rule("future", book).SetValidFrom(f.q.At.Add(time.Minute)).ExecX(f.ctx)
	old := f.rule("expired", book).SetValidUntil(f.q.At).SaveX(f.ctx)
	frozen := f.rule("frozen", book).SetRevokedAt(f.q.At).SaveX(f.ctx)
	// 其他账套不影响本账套即使引用编号相同。
	f.rule("other", book+1).ExecX(f.ctx)
	f.pending(old, book+1)
	f.pending(frozen, book)
	v := f.read(0)
	if v.Rules != 3 || v.Tasks != 1 {
		t.Fatalf("依赖规则 %d 项，任务 %d 项", v.Rules, v.Tasks)
	}
}

// TestScopeViewAmbiguousRule 不明规则不能静默当作无影响。
func TestScopeViewAmbiguousRule(t *testing.T) {
	f := setup(t)
	f.rule("corrupt", f.q.BookID).SetNodes([]byte(`[{"roleId":"未知"}]`)).ExecX(f.ctx)
	f.reject(roles.ErrConflict)
}
