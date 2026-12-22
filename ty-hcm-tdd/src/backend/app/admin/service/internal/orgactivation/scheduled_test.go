// 写入新的岗位和成员后，在同一事务复核已批准但尚未应用的停用日。
package orgactivation_test

import (
	"testing"
	"time"

	"go-wind-admin/app/admin/service/internal/orgactivation"
)

// retiring 模拟今日仍在使用、有原目录版本且获批将在未来停用的部门。
func (f *fixture) retiring(name string, offset int) uint32 {
	id := f.current(f.q.Root, name).ID
	f.closeVersion(id, offset)
	f.revision(id, f.q.Root, offset).SetStatus("OFF").ExecX(f.ctx)
	return id
}

// TestCheckLinks 不同组织的截止日各自独立，调入已核准停用的部门须核对余期。
func TestCheckLinks(t *testing.T) {
	f := setup(t)
	a, b := f.retiring("甲部", 1), f.retiring("乙部", 3)
	tx, err := f.db.Tx(f.ctx)
	expect(t, err, nil)
	defer func() { expect(t, tx.Rollback(), nil) }()
	// 乙部岗位在乙部停用当天截止，晚于甲部停用日仍可成立。
	post := tx.Position.Create().SetTenantID(f.q.TenantID).SetOrgUnitID(b).SetCode("step").SetName("临时岗位").
		SetStatus("ON").SetEndAt(f.q.At.Add(72 * time.Hour)).SaveX(f.ctx)
	expect(t, orgactivation.CheckLinks(f.ctx, tx.Client(), f.q.TenantID), nil)
	// 同一岗位转入更早停用的甲部会跨越已批期限。
	tx.Position.UpdateOne(post).SetOrgUnitID(a).ExecX(f.ctx)
	expect(t, orgactivation.CheckLinks(f.ctx, tx.Client(), f.q.TenantID), orgactivation.ErrInUse)
	expect(t, orgactivation.CheckLinks(f.ctx, tx.Client(), f.q.TenantID+1), nil)
	tx.Position.UpdateOne(post).SetStatus("OFF").ExecX(f.ctx)
	expect(t, orgactivation.CheckLinks(f.ctx, tx.Client(), f.q.TenantID), nil)
}

// TestCheckLinksMember 待生效的成员直接归属和多组织关系都受约束。
func TestCheckLinksMember(t *testing.T) {
	f := setup(t)
	id := f.retiring("甲部", 1)
	tenant := f.q.TenantID
	m := f.db.Membership.Query().OnlyX(f.ctx)
	f.db.Membership.UpdateOne(m).SetOrgUnitID(id).SetStatus("PENDING").ExecX(f.ctx)
	expect(t, orgactivation.CheckLinks(f.ctx, f.db, tenant), orgactivation.ErrInUse)
	// 直接归属在停用当日结束，独立关系另行核对。
	f.db.Membership.UpdateOne(m).SetEndAt(f.q.At.Add(24 * time.Hour)).ExecX(f.ctx)
	expect(t, orgactivation.CheckLinks(f.ctx, f.db, tenant), nil)
	f.db.MembershipOrgUnit.Create().SetTenantID(tenant).SetMembershipID(m.ID).SetOrgUnitID(id).SetStatus("ACTIVE").ExecX(f.ctx)
	expect(t, orgactivation.CheckLinks(f.ctx, f.db, tenant), orgactivation.ErrInUse)
	expect(t, orgactivation.CheckLinks(f.ctx, f.db, 0), orgactivation.ErrConflict)
}

// TestLateDisable 迟到的投影不能用处理时刻覆盖停用日仍有效的岗位。
func TestLateDisable(t *testing.T) {
	f := setup(t)
	id := f.disabling()
	// 复核时已经结束，但岗位占用了本应停用后的首小时。
	f.db.Position.Create().SetTenantID(f.q.TenantID).SetOrgUnitID(id).SetCode("late").SetName("延后结束").
		SetStatus("ON").SetEndAt(f.q.At.Add(time.Hour)).ExecX(f.ctx)
	q := f.q
	q.At = q.At.Add(2 * time.Hour)
	_, err := f.apply(q)
	expect(t, err, orgactivation.ErrInUse)
	f.auditCount(0, 0)
}
