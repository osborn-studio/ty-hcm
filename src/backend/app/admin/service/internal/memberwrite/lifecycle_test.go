// 空范围、最小撤销输入和外层事务所有权验收。
package memberwrite

import (
	"testing"

	"go-wind-admin/app/admin/service/internal/data/ent/hcmmemberscope"
	"go-wind-admin/app/admin/service/internal/data/ent/membershiprole"
)

// TestApplyEmptyScopes 核对空范围仍可分配，但没有成员数据范围。
func TestApplyEmptyScopes(t *testing.T) {
	f := newFixture(t)
	in := f.validInput()
	in.Scopes = nil
	id, err := f.apply(t, in)
	expectError(t, err, nil)
	f.assertAssignment(t, id, in)
	f.assertProjection(t, in, membershiprole.StatusActive)
	count := f.db.HcmMemberScope.Query().Where(hcmmemberscope.AssignmentID(id)).CountX(f.ctx)
	if count != 0 {
		t.Fatalf("空范围分配产生了数据范围：%d", count)
	}
}

// TestApplyOuterRollback 核对被测函数成功后，调用方仍能回滚全部写入。
func TestApplyOuterRollback(t *testing.T) {
	f := newFixture(t)
	tx, err := f.db.Tx(f.ctx)
	expectError(t, err, nil)
	id, err := Apply(f.ctx, tx, f.validInput())
	expectError(t, err, nil)
	if id < 1 {
		t.Fatalf("新分配标识无效：%d", id)
	}
	expectError(t, tx.Rollback(), nil)
	assertNoWrites(t, f)
	if count := f.db.HcmMemberScope.Query().CountX(f.ctx); count != 0 {
		t.Fatalf("外层回滚后留下范围：%d", count)
	}
}

// TestApplyRevokeMinimalInput 核对撤销只依赖目标标识和办理时刻。
func TestApplyRevokeMinimalInput(t *testing.T) {
	f := newFixture(t)
	base := f.validInput()
	target := seedAssignment(t, f, base)
	in := Input{TenantID: base.TenantID, BookID: base.BookID, RoleID: base.RoleID,
		MembershipID: base.MembershipID, ActorID: base.ActorID, At: f.at, Revoke: true}
	id, err := f.apply(t, in)
	expectError(t, err, nil)
	if id != 0 {
		t.Fatalf("最小撤销输入返回分配标识：%d", id)
	}
	assertAssignmentRevocation(t, f, target.ID, true, f.at)
	if count := f.db.MembershipRole.Query().CountX(f.ctx); count != 0 {
		t.Fatalf("无投影的撤销补建了平台关联：%d", count)
	}
}
