// 主键歧义、活跃成员唯一性及账号核准状态的回归验收。
package accountdirectory

import (
	"testing"
	"time"
)

// TestDelegationCountsWithDistinctIDs 账号与成员主键不同仍分别统计双方委托。
func TestDelegationCountsWithDistinctIDs(t *testing.T) {
	f := newFixture(t)
	a := f.addAccount(t, accountSpec{username: "distinct-a", userID: 100, memberID: 200, epoch: true})
	b := f.addAccount(t, accountSpec{username: "distinct-b", userID: 101, memberID: 201, epoch: true})
	ab := f.addBinding(t, bindingInput{account: a, person: "distinct-person-a", bound: f.at.Add(-time.Hour)})
	bb := f.addBinding(t, bindingInput{account: b, person: "distinct-person-b", bound: f.at.Add(-time.Hour)})
	from, until := f.at.Add(-time.Hour), f.at.Add(24*time.Hour)
	f.addDelegation(t, delegationInput{key: "distinct-current", book: f.book, principal: a, delegate: b, from: from, until: until}, ab, bb)
	f.addDelegation(t, delegationInput{key: "distinct-future", book: f.book, principal: b, delegate: a, from: f.at.Add(time.Hour), until: until}, bb, ab)
	first, err := One(f.ctx, f.db, f.scope(), a.user.ID)
	expectError(t, err, nil)
	second, err := One(f.ctx, f.db, f.scope(), b.user.ID)
	expectError(t, err, nil)
	if first.MembershipID != 200 || second.MembershipID != 201 || first.Delegations != 2 || second.Delegations != 2 {
		t.Fatalf("不同主键下委托漏计：first=%+v，second=%+v", first, second)
	}
}

// TestMultipleActiveMembersRejected 多重当前活跃成员存在歧义时不得选择一条放行。
func TestMultipleActiveMembersRejected(t *testing.T) {
	f := newFixture(t)
	a := f.addAccount(t, accountSpec{username: "ambiguous", userID: 110, memberID: 210, epoch: true})
	_, err := f.sqlDB.ExecContext(f.ctx, "DROP INDEX uix_sys_membership_tenant_user")
	expectError(t, err, nil)
	_, err = f.sqlDB.ExecContext(f.ctx, "DROP INDEX uix_sys_membership_tenant_user_primary")
	expectError(t, err, nil)
	f.db.Membership.Create().SetID(211).SetTenantID(f.tenant.ID).SetUserID(a.user.ID).SetStatus("ACTIVE").SaveX(f.ctx)
	rows, total, err := List(f.ctx, f.db, f.scope(), Filter{})
	expectError(t, err, nil)
	if total != 0 || len(rows) != 0 {
		t.Fatalf("多重活跃成员仍被放行：%+v，total=%d", rows, total)
	}
	_, err = One(f.ctx, f.db, f.scope(), a.user.ID)
	expectError(t, err, ErrNotFound)
}

// TestUnapprovedAccountStates 仅正常和停用的已核准账号进入目录。
func TestUnapprovedAccountStates(t *testing.T) {
	f := newFixture(t)
	normal := f.addAccount(t, accountSpec{username: "approved", status: "NORMAL", epoch: true})
	f.addAccount(t, accountSpec{username: "locked", status: "LOCKED", epoch: true})
	f.addAccount(t, accountSpec{username: "pending", status: "PENDING", epoch: true})
	rows, total, err := List(f.ctx, f.db, f.scope(), Filter{})
	expectError(t, err, nil)
	assertAccountIDs(t, rows, total, normal.user.ID)
}
