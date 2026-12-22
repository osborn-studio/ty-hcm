// 交接须把变更意图和确认标识分开，管理员首次关联应明确告知保留结果。
package adminchange

import (
	api "go-wind-admin/api/gen/go/hcm/service/v1"
	"testing"
)

// TestAdminContract 确认时不可更换生效时间、期限、原因或账套。
func TestAdminContract(t *testing.T) {
	c := (&api.AdminConfirm{}).ProtoReflect().Descriptor().Fields()
	if c.Len() != 4 || c.ByName("ticket") == nil || c.ByName("request_key") == nil || c.ByName("user_id") == nil || c.ByName("action") == nil {
		t.Fatal("确认参数含可变意图或缺失标识")
	}
	if (&api.AccountImpact{}).ProtoReflect().Descriptor().Fields().ByName("preserves_admin") == nil {
		t.Fatal("缺少首绑保留管理权限的提示")
	}
}
