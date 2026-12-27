// 真实投递不得通过未认证或借用办事账号的后台请求取走。
package data

import (
	"errors"
	"testing"

	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/roles"
	"go-wind-admin/pkg/entgo/viewer"
)

// TestPER0039JobLock 普通经办账号即使提供同一事项号也不能作为任务领取。
func TestPER0039JobLock(t *testing.T) {
	db := followupDatabase(t)
	q := deliveryClaim(t, db)
	ctx := viewer.WithMember(t.Context(), 1, 1)
	err := staffTransaction(ctx, db, func(tx *ent.Tx) error {
		_, e := ClaimDelivery(ctx, tx, q)
		return e
	})
	if !errors.Is(err, roles.ErrForbidden) {
		t.Fatal("人员请求借用投递身份", err)
	}
	// 拒绝不能消耗首次投递机会。
	if l := mustClaim(t, db, q, "SEND"); l.Attempt != 1 {
		t.Fatal("未授权请求已占租约")
	}
}
