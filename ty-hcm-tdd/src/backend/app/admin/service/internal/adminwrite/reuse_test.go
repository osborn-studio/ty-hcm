// 重新增设不得使任何旧授权重新生效。
package adminwrite_test

import (
	"testing"

	"go-wind-admin/app/admin/service/internal/adminscope"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmassignment"
	"go-wind-admin/app/admin/service/internal/data/ent/membershiprole"
	"go-wind-admin/app/admin/service/internal/roles"
)

// TestReAdd 取消预约后可以重新办理，历史行保留且平台关联唯一。
func TestReAdd(t *testing.T) {
	f := prepare(t, memory(t))
	f.apply(t, f.in, nil)
	f.apply(t, f.end("REMOVE", f.in.Now), nil)
	// 重新增设从当前生效，新旧时间段不同。
	in := f.in
	in.From = in.Now
	f.apply(t, in, nil)
	rows, err := adminscope.Timeline(f.ctx, f.db, in.Actor.TenantID, in.Now)
	expect(t, err, nil)
	if len(rows) != 2 || rows[1].UserID != in.Target.ID || !rows[1].Start.Equal(in.Now) ||
		f.db.HcmAssignment.Query().Where(hcmassignment.MembershipID(int64(in.Target.MembershipID))).CountX(f.ctx) != 2 {
		t.Fatal("撤销后重新增设的管理时段或历史不符")
	}
}

// TestDormantRole 原分配仍然开放时不能借新申请复活停用的平台关联。
func TestDormantRole(t *testing.T) {
	f := prepare(t, memory(t))
	f.apply(t, f.in, nil)
	f.db.MembershipRole.Update().Where(membershiprole.MembershipID(f.in.Target.MembershipID)).
		SetStatus("DISABLED").ExecX(f.ctx)
	// 新申请与旧分配虽不重叠，原范围仍不能恢复。
	in := f.in
	in.From, in.Until = in.Now, in.From
	f.apply(t, in, roles.ErrConflict)
}
