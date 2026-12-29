// 仅直授的经办通过选账后仍没有平台角色。
package identity

import (
	"context"
	"testing"

	"go-wind-admin/app/admin/service/internal/data/ent"
)

// TestPERPage0004Enter 无可保留的角色时不再读取同一批角色归属。
func TestPERPage0004Enter(t *testing.T) {
	f := selectFixture(t)
	f.db.Intercept(ent.InterceptFunc(func(next ent.Querier) ent.Querier {
		return ent.QuerierFunc(func(ctx context.Context, q ent.Query) (ent.Value, error) {
			t.Errorf("空角色交集仍在查库 %T", q)
			return next.Query(ctx, q)
		})
	}))
	a := Actor{TenantID: f.tenantID, UserID: f.userID, MembershipID: f.memberID}
	got, err := f.manager.enter(f.ctx, a, BookOption{ID: 1})
	if err != nil || got.BookID != 1 || len(got.Roles) != 0 || got.Admin {
		t.Fatal("选账后身份变化", err)
	}
}
