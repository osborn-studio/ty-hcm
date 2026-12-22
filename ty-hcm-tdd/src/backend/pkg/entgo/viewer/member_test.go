// 验证成员上下文不能获得系统权限。
package viewer

import (
	"github.com/tx7do/go-crud/viewer"
	"testing"
)

// TestMember 只接受明确身份并清除继承的系统权限。
func TestMember(t *testing.T) {
	ctx := NewSystemViewerContext(t.Context())
	v := viewer.MustFromContext(WithMember(ctx, 12, 16))
	if v.UserID() != 12 || v.TenantID() != 16 || !v.IsTenantContext() || v.IsSystemContext() || v.IsPlatformContext() || v.HasPermission("read", "all") {
		t.Fatal("成员视图不正确")
	}
	empty := viewer.MustFromContext(WithMember(ctx, 0, 0))
	if empty.IsTenantContext() || empty.IsPlatformContext() || empty.IsSystemContext() {
		t.Fatal("无身份不能切换成系统视图")
	}
}
