// 预约审批与实际生效应使用同样的 Holo 成员状态及截止时刻。
package orgactivation_test

import (
	"testing"
	"time"

	"go-wind-admin/app/admin/service/internal/orgactivation"
)

// TestCanDisable 当前和即将有效的成员都要释放，到停用时刻刚好到期则保留旧记录。
func TestCanDisable(t *testing.T) {
	f := setup(t)
	id := f.current(f.q.Root, "待停部门").ID
	q := f.q
	q.At = f.q.At.Add(48 * time.Hour)
	m := f.db.Membership.Query().OnlyX(f.ctx)
	f.db.Membership.UpdateOne(m).SetOrgUnitID(id).SetStatus("INVITED").ExecX(f.ctx)
	expect(t, orgactivation.CanDisable(f.ctx, f.db, q, id), orgactivation.ErrInUse)
	// 企业直接归属恰好到期，不抵消仍然待生效的独立关联。
	f.db.Membership.UpdateOne(m).SetEndAt(q.At).ExecX(f.ctx)
	expect(t, orgactivation.CanDisable(f.ctx, f.db, q, id), nil)
	link := f.db.MembershipOrgUnit.Create().SetTenantID(q.TenantID).SetOrgUnitID(id).SetMembershipID(m.ID).
		SetStatus("PENDING").SetStartAt(q.At.Add(time.Hour)).SaveX(f.ctx)
	expect(t, orgactivation.CanDisable(f.ctx, f.db, q, id), orgactivation.ErrInUse)
	// 已主动撤销的关联不再形成依赖。
	f.db.MembershipOrgUnit.UpdateOne(link).SetStatus("INACTIVE").ExecX(f.ctx)
	expect(t, orgactivation.CanDisable(f.ctx, f.db, q, id), nil)
	expect(t, orgactivation.CanDisable(f.ctx, f.db, q, 0), orgactivation.ErrConflict)
	q.TenantID++
	expect(t, orgactivation.CanDisable(f.ctx, f.db, q, id), orgactivation.ErrConflict)
}
