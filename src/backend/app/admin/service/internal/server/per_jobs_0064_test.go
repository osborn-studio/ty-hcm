// 导出到期清理不得把办理人的上下文当作后台来源。
package server_test

import (
	"errors"
	"testing"

	"go-wind-admin/app/admin/service/internal/perstore"
	"go-wind-admin/app/admin/service/internal/roles"
	"go-wind-admin/pkg/entgo/viewer"
)

// TestPER0064CleanupJob 对同一份真实过期材料，办理身份失败后仅系统任务能够清理。
func TestPER0064CleanupJob(t *testing.T) {
	f := newExportExpiryFixture(t)
	f.seed(t)
	ctx := viewer.WithMember(t.Context(), f.owner, uint32(f.book.TenantID))
	count, err := perstore.CleanExpiredExports(ctx, f.db, f.expires)
	if !errors.Is(err, roles.ErrForbidden) || count != 0 {
		t.Fatal("办理身份进入后台清理", count, err)
	}
	f.requireState(t, false)
	f.requireCount(t, f.expires, 1)
	f.requireState(t, true)
}
