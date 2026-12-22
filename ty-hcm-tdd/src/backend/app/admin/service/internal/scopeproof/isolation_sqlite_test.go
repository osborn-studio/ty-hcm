// 相同角色两名成员的分配互相独立，按当前登录账号回读。
package scopeproof

import (
	"database/sql"
	"go-wind-admin/app/admin/service/internal/cleanup"
	"testing"
)

// second 使用同一企业、账套、角色和上限，为另一名成员建立独立分配。
func (f *fixture) second() *fixture {
	next := *f
	db, ctx, k := f.db, f.ctx, &next.key
	k.UserID = db.User.Create().SetTenantID(k.TenantID).SetUsername("second").SetRealname("第二人").SetStatus("NORMAL").SaveX(ctx).ID
	k.MembershipID = db.Membership.Create().SetTenantID(k.TenantID).SetUserID(k.UserID).SetIsPrimary(true).SaveX(ctx).ID
	db.HcmAccountEpoch.Create().SetID(int64(k.UserID)).ExecX(ctx)
	next.bind = db.HcmPersonBinding.Create().SetUserID(int64(k.UserID)).SetBoundAt(k.At).
		SetPersonKey("p2").SetEvidenceRef("v1").SaveX(ctx).ID
	db.MembershipRole.Create().SetTenantID(k.TenantID).SetMembershipID(k.MembershipID).
		SetRoleID(f.role).SetStatus("ACTIVE").ExecX(ctx)
	next.assignment = next.newAssignment(f.book, f.role)
	return &next
}

// TestIndependentStores 同一角色分别绑定两家店，撤销一人后另一人仍按本人的旧分配回读。
func TestIndependentStores(t *testing.T) {
	one := withScope(t)
	two := one.second()
	g := one.db.HcmGrant.Query().OnlyIDX(one.ctx)
	two.put(two.assignment, g, two.role).SetScopeKind("STORE").SetScopeKey("st2").SetGroupKey("w2").ExecX(two.ctx)
	if one.expect(1)[0].ObjectID != "east" || two.expect(1)[0].ObjectID != "west" {
		t.Fatal("同一角色的两位店长串读")
	}
	one.db.HcmAssignment.UpdateOneID(one.assignment).SetRevokedAt(one.key.At).ExecX(one.ctx)
	one.expect(0)
	if two.expect(1)[0].ObjectID != "west" {
		t.Fatal("单撤影响其他成员")
	}
}

// TestReadTransaction 在既有只读事务中回读，不另启连接；事务结束后不得继续返回旧值。
func TestReadTransaction(t *testing.T) {
	f := withScope(t)
	tx, err := f.db.BeginTx(f.ctx, &sql.TxOptions{ReadOnly: true, Isolation: sql.LevelRepeatableRead})
	if err != nil {
		t.Fatal(err)
	}
	defer cleanup.Finish(tx.Rollback)
	if rows, err := Current(t.Context(), tx.Client(), f.key); err != nil || len(rows) != 1 {
		t.Fatal("只读事务回读失败", err)
	}
	// 结束事务后重复读取，应明确返回错误。
	if err := tx.Rollback(); err != nil {
		t.Fatal(err)
	}
	if rows, err := Current(t.Context(), tx.Client(), f.key); err == nil || len(rows) > 0 {
		t.Fatal("读取失败未停止")
	}
}
