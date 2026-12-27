// 受保护管理员由原账套的管理批准支撑，和普通业务角色来源分开。
package grantbasis

import (
	"context"
	"fmt"
	"time"

	"go-wind-admin/app/admin/service/internal/data/ent"
)

// Management 调用者已完成原账套专属管理范围和批准核验，证据指向原管理分配。
func Management(ctx context.Context, tx *ent.Tx, a *ent.HcmAssignment, at time.Time) error {
	if a.BindingID == nil {
		// 初始管理分配保留批准原件，首次本人绑定后才有可登记的真实关联。
		return nil
	}
	g := Grant{Tenant: a.TenantID, Book: a.BookID, Kind: Assignment, Row: a.ID, Binding: *a.BindingID, At: at}
	ref := fmt.Sprintf("admin:assignment:%d:v%d", a.ID, a.Version)
	return g.basis(tx, "INDEPENDENT", ref).SetNillableEndAt(a.RevokedAt).Exec(ctx)
}
