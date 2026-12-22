// 用户编辑中的角色分配应在写入前批量校验全部意图。
package allocation

import (
	"errors"
	"testing"
	"time"

	api "go-wind-admin/api/gen/go/hcm/service/v1"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/roles"
)

// TestEditorTarget 不能自授、混入其他账号或对同一角色重复办理。
func TestEditorTarget(t *testing.T) {
	a := roles.Actor{Admin: true, TenantID: 1, BookID: 2, UserID: 3, MembershipID: 4, Epoch: 1}
	q := EditorQuery{Actor: a, At: time.Now(), Guard: 8, UserID: 7}
	in := &api.AllocationInput{RoleId: 6, UserId: 7, Action: "REVOKE", GuardVersion: 8, RequestKey: "edit", Reason: "测试", SourceVersion: "v1"}
	// 非法操作不进入目录读取。
	check := func(want error, inputs ...*api.AllocationInput) {
		t.Helper()
		_, _, err := ApplyEditor(t.Context(), new(ent.Tx), q, inputs)
		if !errors.Is(err, want) {
			t.Fatalf("授权校验错误 %v，期望 %v", err, want)
		}
	}
	check(roles.ErrInvalid, in, in)
	q.UserID = 9
	check(roles.ErrInvalid, in)
	// 无论哪种业务操作都必须由独立管理人办理。
	q.UserID = a.UserID
	in.UserId = a.UserID
	check(roles.ErrForbidden, in)
}
