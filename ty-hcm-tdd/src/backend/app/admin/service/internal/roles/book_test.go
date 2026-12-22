// PostgreSQL 事务内只允许所选且仍有管理资格的账套。
package roles

import (
	"context"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/scopetest"
	"testing"
)

// bookChoice 模拟服务端当前选账依据。
type bookChoice int64

func (c bookChoice) Current(id int64) bool { return id == int64(c) }
func (c bookChoice) Revision() uint64      { return uint64(c) }

// TestBookAdmission 两项管理资格不互相替代，撤销选择时不得再进入回调。
func TestBookAdmission(t *testing.T) {
	s, a := postgresStore(t)
	other := scopetest.Grant(t, s.client, scopetest.Principal{Tenant: a.TenantID, User: a.UserID, Member: a.MembershipID})
	calls := 0
	op := AccountOperation{Write: true, Run: func(context.Context, *ent.Tx, AccountSnapshot) error { calls++; return nil }}
	expect(t, s.WithAccounts(t.Context(), a, op), ErrForbidden)
	// 仅新装配接受本人明确的选账状态。
	a.SelectionEnabled = true
	a.Choice = bookChoice(a.BookID)
	expect(t, s.WithAccounts(t.Context(), a, op), nil)
	a.BookID = other
	expect(t, s.WithAccounts(t.Context(), a, op), ErrForbidden)
	a.Choice = bookChoice(other)
	expect(t, s.WithAccounts(t.Context(), a, op), nil)
	a.Choice = nil
	expect(t, s.WithAccounts(t.Context(), a, op), ErrForbidden)
	if calls != 2 {
		t.Fatal("错误账套进入回调")
	}
}
