// 账号入口通过同一授权快照处理查询与写入，过期会话不能进入回调。
package roles

import (
	"context"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"testing"
)

// TestAccountAdmission 用真实数据库验证账号版本、账套和租户的二次核验。
func TestAccountAdmission(t *testing.T) {
	s, a := postgresStore(t)
	calls := 0
	op := AccountOperation{TargetID: a.UserID, Write: true, Run: func(ctx context.Context, tx *ent.Tx, v AccountSnapshot) error {
		// 判定时刻与授权版本必须已取得。
		if v.Now.IsZero() || v.Guard < 1 {
			t.Fatal("缺失授权依据")
		}
		calls++
		return nil
	}}
	expect(t, s.WithAccounts(t.Context(), a, op), nil)
	a.BookID++
	expect(t, s.WithAccounts(t.Context(), a, op), ErrForbidden)
	a.BookID--
	a.Epoch++
	expect(t, s.WithAccounts(t.Context(), a, op), ErrForbidden)
	if calls != 1 {
		t.Fatal("过期身份进入账号事务")
	}
}

// TestAccountRollback 验证确认失败后控制版本无变化。
func TestAccountRollback(t *testing.T) {
	s, a := postgresStore(t)
	var last int64
	op := AccountOperation{Write: true, Run: func(ctx context.Context, tx *ent.Tx, v AccountSnapshot) error {
		last = v.Guard
		err := tx.HcmTenantGuard.UpdateOneID(int64(a.TenantID)).AddVersion(1).Exec(ctx)
		expect(t, err, nil)
		return ErrConflict
	}}
	expect(t, s.WithAccounts(t.Context(), a, op), ErrConflict)
	op.Write = false
	op.Run = func(ctx context.Context, tx *ent.Tx, v AccountSnapshot) error {
		if last < 1 || v.Guard != last {
			t.Fatal("失败后版本变化")
		}
		return nil
	}
	expect(t, s.WithAccounts(t.Context(), a, op), nil)
}
