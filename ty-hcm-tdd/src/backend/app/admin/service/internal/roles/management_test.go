// 管理操作不可使用无成员范围的旧身份。
package roles

import (
	"go-wind-admin/pkg/entgo/viewer"
	"testing"
	"time"
)

// TestRoleScopeRecheck 预览后失去唯一管理范围，原预览和列表均须失效。
func TestRoleScopeRecheck(t *testing.T) {
	s := newTestStore(t)
	a := makeActor(t, s)
	c := prepared(t, s, a, createInput("管理范围验收"))
	ctx := viewer.NewSystemViewerContext(t.Context())
	// 在隔离库模拟授权自然到期，平台角色仍在。
	s.client.HcmMemberScope.Update().SetRevokedAt(time.Now().Add(-time.Second)).SaveX(ctx)
	_, err := s.Change(t.Context(), a, c)
	expect(t, err, ErrForbidden)
	_, _, err = s.List(t.Context(), a, Filter{})
	expect(t, err, ErrForbidden)
	// 失败时不得创建角色或受理命令。
	if s.client.HcmCommand.Query().CountX(ctx) != 0 || s.client.HcmRoleProfile.Query().CountX(ctx) != 4 {
		t.Fatal("失权后仍然落库")
	}
}

// TestRoleEpochRecheck 身份变化时不能用新版本替代该请求携带的旧身份。
func TestRoleEpochRecheck(t *testing.T) {
	s := newTestStore(t)
	a := makeActor(t, s)
	ctx := viewer.NewSystemViewerContext(t.Context())
	// 服务层解析完会话后、仓储获得锁之前发生换绑。
	s.client.HcmAccountEpoch.UpdateOneID(int64(a.UserID)).AddVersion(1).SaveX(ctx)
	_, _, err := s.List(t.Context(), a, Filter{})
	expect(t, err, ErrForbidden)
}
