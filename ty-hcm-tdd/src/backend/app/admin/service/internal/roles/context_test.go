// 角色目录的企业级幂等与范围级预览分别验证。
package roles

import (
	"testing"
	"time"

	"go-wind-admin/app/admin/service/internal/scopetest"
	"go-wind-admin/pkg/entgo/viewer"
)

// TestRolePrincipalChanged 认证结束后变更账号状态，提交与读取必须按锁后时刻重新核对。
func TestRolePrincipalChanged(t *testing.T) {
	for _, cause := range []string{"expired", "locked", "archived"} {
		t.Run(cause, func(t *testing.T) {
			s := newTestStore(t)
			a := makeActor(t, s)
			input := prepared(t, s, a, createInput("旧身份请求"))
			changeIdentity(t, s, a, cause)
			_, err := s.Change(t.Context(), a, input)
			expect(t, err, ErrForbidden)
			_, _, err = s.List(t.Context(), a, Filter{})
			expect(t, err, ErrForbidden)
		})
	}
}

// changeIdentity 只在独立测试库中模拟认证和提交之间的状态变化。
func changeIdentity(t *testing.T, s *Store, a Actor, cause string) {
	t.Helper()
	ctx := viewer.NewSystemViewerContext(t.Context())
	now := time.Now()
	switch cause {
	case "expired":
		s.client.Tenant.UpdateOneID(a.TenantID).SetExpiredAt(now.Add(-time.Minute)).ExecX(ctx)
	case "locked":
		s.client.User.UpdateOneID(a.UserID).SetLockedUntil(now.Add(time.Hour)).ExecX(ctx)
	case "archived":
		s.client.HcmRoleProfile.Update().SetArchivedAt(now).ExecX(ctx)
	}
}

// switchBook 授权依据变成另一套，身份代次和角色目录均未变。
func switchBook(t *testing.T, s *Store, a Actor) Actor {
	t.Helper()
	ctx := viewer.NewSystemViewerContext(t.Context())
	s.client.HcmBook.UpdateOneID(a.BookID).SetStatus("DISABLED").ExecX(ctx)
	a.BookID = scopetest.Grant(t, s.client, scopetest.Principal{Tenant: a.TenantID, User: a.UserID, Member: a.MembershipID})
	return a
}

// TestRolePreviewBoundToBook 旧账套的未确认预览不能被下一账套使用。
func TestRolePreviewBoundToBook(t *testing.T) {
	s := newTestStore(t)
	a := makeActor(t, s)
	input := prepared(t, s, a, createInput("新账套操作"))
	next := switchBook(t, s, a)
	_, err := s.Change(t.Context(), a, input)
	expect(t, err, ErrForbidden)
	_, err = s.Change(t.Context(), next, input)
	expect(t, err, ErrConflict)
}

// TestRoleStableReplay 企业级角色的同一笔受理记录不能因账套变化而丢失。
func TestRoleStableReplay(t *testing.T) {
	s := newTestStore(t)
	a := makeActor(t, s)
	input := prepared(t, s, a, createInput("企业已受理"))
	row, err := s.Change(t.Context(), a, input)
	expect(t, err, nil)
	next := switchBook(t, s, a)
	again, err := s.Change(t.Context(), next, input)
	expect(t, err, nil)
	// 当前仍有企业角色管理权，只能拿到原结果。
	if row != again || s.client.HcmCommand.Query().CountX(viewer.NewSystemViewerContext(t.Context())) != 1 {
		t.Fatal("同一身份重复受理或未返回原结果")
	}
	input.Description = "新的请求内容"
	_, err = s.Change(t.Context(), next, input)
	expect(t, err, ErrConflict)
}

// TestRoleCrossTenantUser 导入错误关系时其他企业的账号不能仅凭本企业的成员记录获权。
func TestRoleCrossTenantUser(t *testing.T) {
	s := newTestStore(t)
	a, other := makeActor(t, s), makeActor(t, s)
	ctx := viewer.NewSystemViewerContext(t.Context())
	a.UserID = other.UserID
	a.MembershipID = s.client.Membership.Create().SetTenantID(a.TenantID).SetUserID(a.UserID).SetIsPrimary(true).SetStatus("ACTIVE").SaveX(ctx).ID
	grantAdmin(t, s, a)
	a.BookID = scopetest.Grant(t, s.client, scopetest.Principal{Tenant: a.TenantID, User: a.UserID, Member: a.MembershipID})
	_, _, err := s.List(t.Context(), a, Filter{})
	expect(t, err, ErrForbidden)
	_, err = s.Preview(t.Context(), a, createInput("跨企业请求"))
	expect(t, err, ErrForbidden)
}
