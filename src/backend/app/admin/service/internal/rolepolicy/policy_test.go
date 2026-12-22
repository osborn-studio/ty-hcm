// 业务模板受控查询和确认不能绕过已有事务与目标角色。
package rolepolicy

import (
	"errors"
	"testing"
	"time"

	"go-wind-admin/app/admin/service/internal/roles"
)

// TestRequiredTransaction 调用方必须在已验证的角色变更事务内操作。
func TestRequiredTransaction(t *testing.T) {
	q := Query{TenantID: 1, UserID: 2, RoleID: 3, BookIDs: []int64{4}, At: time.Now(), Reason: "核准调整"}
	draft := []Rule{{BookID: 4, ItemID: "roster", SourceVersion: "v1", ObjectIDs: []string{"store"}, Until: q.At.Add(time.Hour)}}
	// 所有调用均需现有事务。
	if _, err := Read(t.Context(), nil, q); !errors.Is(err, roles.ErrInvalid) {
		t.Fatal("无事务读取", err)
	}
	if _, err := Check(t.Context(), nil, q, draft); !errors.Is(err, roles.ErrInvalid) {
		t.Fatal("无事务核准", err)
	}
	if err := Apply(t.Context(), nil, q, draft); !errors.Is(err, roles.ErrInvalid) {
		t.Fatal("无事务写入", err)
	}
}
