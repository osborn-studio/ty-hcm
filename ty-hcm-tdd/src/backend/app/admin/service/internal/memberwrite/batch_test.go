// 用户编辑同批办理两种角色，跨账套继续共用原有平台关联。
package memberwrite

import (
	"testing"
	"time"

	"go-wind-admin/app/admin/service/internal/data/ent/membershiprole"
)

// TestBatchRoles 同时处理预约、即时分配与撤销，其他账套继续可用。
func TestBatchRoles(t *testing.T) {
	f := newFixture(t)
	a, b := f.validInput(), f.validInput()
	b.RoleID++
	b.From = f.at.Add(time.Hour)
	// 另一账套有相同角色且截止更晚。
	other := a
	other.BookID++
	other.Until = other.Until.Add(time.Hour)
	_, err := f.apply(t, other)
	expectError(t, err, nil)
	ids := f.applyBatch(t, []Input{a, b})
	if ids[a.RoleID] <= 0 || ids[b.RoleID] <= 0 || ids[a.RoleID] == ids[b.RoleID] {
		t.Fatal("未按角色返回新分配")
	}
	f.assertScopes(t, ids[a.RoleID], a)
	f.assertScopes(t, ids[b.RoleID], b)
	f.assertProjection(t, other, membershiprole.StatusActive)
	f.assertProjection(t, b, membershiprole.StatusPending)
	// 撤销一个并改配另一个。
	f.replaceBatch(t, a, b, other)
}

// replaceBatch 跨账套保留与当前改配在同一次办理生效。
func (f *fixture) replaceBatch(t *testing.T, a, b, other Input) {
	t.Helper()
	a.Revoke, a.Scopes = true, nil
	b.From, b.Until = f.at, f.until.Add(-time.Hour)
	ids := f.applyBatch(t, []Input{b, a})
	if ids[a.RoleID] != 0 || ids[b.RoleID] <= 0 {
		t.Fatal("撤销回执混入新分配")
	}
	f.assertProjection(t, other, membershiprole.StatusActive)
	f.assertProjection(t, b, membershiprole.StatusActive)
	// 所有账套最后一个分配撤销后停用既有关联。
	b.Revoke, b.Scopes = true, nil
	f.applyBatch(t, []Input{b})
	row := f.db.MembershipRole.Query().Where(membershiprole.RoleID(uint32(b.RoleID))).OnlyX(f.ctx)
	if row.Status != membershiprole.StatusDisabled || !row.EndAt.Equal(f.at) {
		t.Fatal("末项撤销未停用投影")
	}
}

// applyBatch 在已有事务办理一次多角色变更。
func (f *fixture) applyBatch(t *testing.T, inputs []Input) map[int64]int64 {
	t.Helper()
	tx, err := f.db.Tx(f.ctx)
	expectError(t, err, nil)
	ids, err := ApplyBatch(f.ctx, tx, inputs)
	if err != nil {
		_ = tx.Rollback()
		t.Fatal(err)
	}
	expectError(t, tx.Commit(), nil)
	return ids
}
