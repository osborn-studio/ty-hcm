// 停用不得误撤其他角色，重新启用也不能恢复过期授权。
package roles

import (
	"context"
	"fmt"
	"testing"
	"time"

	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmassignment"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmmemberscope"
	"go-wind-admin/app/admin/service/internal/data/ent/hook"
)

// assignTest 同一成员建立两个不重叠的分配时段。
func assignTest(t *testing.T, s *Store, a Actor, r Row) {
	now := time.Now()
	tid, id := int64(a.TenantID), int64(r.ID)
	current := s.client.HcmAssignment.Create().SetTenantID(tid).SetBookID(1).SetMembershipID(1).SetRoleID(id).
		SetAssignedBy(int64(a.UserID)).SetReason("当班").SetValidFrom(now.Add(-time.Hour)).SetValidUntil(now.Add(time.Hour)).SaveX(t.Context())
	future := s.client.HcmAssignment.Create().SetTenantID(tid).SetBookID(1).SetMembershipID(1).SetRoleID(id).
		SetAssignedBy(int64(a.UserID)).SetReason("预约").SetValidFrom(now.Add(time.Hour)).SetValidUntil(now.Add(2 * time.Hour)).SaveX(t.Context())
	addScope(t, s, current)
	addScope(t, s, future)
}

// addScope 对应的成员范围有各自独立的有效期。
func addScope(t *testing.T, s *Store, assignment *ent.HcmAssignment) {
	s.client.HcmMemberScope.Create().SetTenantID(assignment.TenantID).SetBookID(1).SetRoleID(assignment.RoleID).
		SetAssignmentID(assignment.ID).SetGrantID(1).SetScopeKey("1").SetScopeKind("STORE").
		SetSourceVersion("1").SetReason("调店").SetDateFrom(assignment.ValidFrom).SetDateTo(assignment.ValidUntil).
		SetValidFrom(assignment.ValidFrom).SetValidUntil(assignment.ValidUntil).SaveX(t.Context())
}

// pendingRole 创建已有审批引用，验证停用后必须显式恢复。
func pendingRole(t *testing.T, s *Store, a Actor, r Row) {
	now := time.Now()
	tid := int64(a.TenantID)
	rule := s.client.HcmFlowRule.Create().SetTenantID(tid).SetBookID(1).SetRuleKey("review").SetCompanyKey("1").
		SetBusinessCode("dept").SetFormKey("change").SetScopeSpec([]byte("{}")).
		SetNodes([]byte(fmt.Sprintf(`[{"roleId":"%d"}]`, r.ID))).SetPublishedBy(int64(a.UserID)).
		SetValidFrom(now.Add(-time.Hour)).SetValidUntil(now.Add(time.Hour)).SaveX(t.Context())
	revision := s.client.HcmRevision.Create().SetTenantID(tid).SetBookID(1).SetCaseID(1).SetRevisionNo(1).SetOwnerMemberID(1).
		SetOwnerBindingID(1).SetFormKey("change").SetFormVersion("1").SetPayload([]byte("{}")).SetFlowRuleID(rule.ID).
		SetCurrentStep(1).SetApprovalState("PENDING").SaveX(t.Context())
	s.client.HcmTask.Create().SetTenantID(tid).SetBookID(1).SetRevisionID(revision.ID).SetRoleID(int64(r.ID)).
		SetNodeCode("R").SetStepNo(1).SetState("OPEN").SetResolution([]byte("{}")).SaveX(t.Context())
}

// TestRoleDisable 验证在途、预约、成员去重和撤权效果。
func TestRoleDisable(t *testing.T) {
	s := newTestStore(t)
	a := makeActor(t, s)
	// 按创建和启用顺序准备可分配角色。
	r := submit(t, s, a, createInput("店长"))
	r = submit(t, s, a, nextAction(r, "ENABLE"))
	disable := nextAction(r, "DISABLE")
	stale := prepared(t, s, a, disable)
	assignTest(t, s, a, r)
	pendingRole(t, s, a, r)
	_, err := s.Change(t.Context(), a, stale)
	expect(t, err, ErrConflict)
	p, err := s.Preview(t.Context(), a, disable)
	expect(t, err, nil)
	// 同时核对成员去重和未结引用。
	if p.Members != 1 || p.Tasks != 1 || p.Rules != 1 {
		t.Fatalf("影响数量不准确 %+v", p)
	}
	r = submit(t, s, a, disable)
	confirmBlocked(t, s, a, r)
}

// confirmBlocked 复启不能恢复旧授权，审批条件仍需重新核准。
func confirmBlocked(t *testing.T, s *Store, a Actor, r Row) {
	ctx := t.Context()
	_, err := s.Preview(ctx, a, nextAction(r, "ARCHIVE"))
	expect(t, err, ErrConflict)
	submit(t, s, a, nextAction(r, "ENABLE"))
	qty := s.client.HcmAssignment.Query().Where(hcmassignment.RevokedAtNotNil()).CountX(ctx)
	scopes := s.client.HcmMemberScope.Query().Where(hcmmemberscope.RevokedAtNotNil()).CountX(ctx)
	// 当前分配和预约分配都需要终止。
	if qty != 2 || scopes != 2 {
		t.Fatal("生效或预约范围未完全撤销")
	}
	// 复启角色不能隐式恢复审批。
	if s.client.HcmTask.Query().OnlyX(ctx).State != "BLOCKED" || s.client.HcmRevision.Query().OnlyX(ctx).ApprovalState != "BLOCKED" {
		t.Fatal("未保留受阻任务")
	}
}

// TestRoleAuditAtomic 原子性验证，事件故障不得留下业务变更。
func TestRoleAuditAtomic(t *testing.T) {
	s := newTestStore(t)
	a := makeActor(t, s)
	c := prepared(t, s, a, createInput("财务"))
	s.client.HcmEvent.Use(func(ent.Mutator) ent.Mutator {
		return hook.HcmEventFunc(func(context.Context, *ent.HcmEventMutation) (ent.Value, error) { return nil, ErrForbidden })
	})
	_, err := s.Change(t.Context(), a, c)
	expect(t, err, ErrForbidden)
	_, count, err := s.List(t.Context(), a, Filter{})
	expect(t, err, nil)
	// 审计失败后不得残留角色或幂等占位。
	if count != 4 || s.client.HcmCommand.Query().CountX(t.Context()) != 0 {
		t.Fatal("事件失败后存在残留写入")
	}
}
