// 管理员增设只允许引用当前账套的管理授权。
package adminwrite_test

import (
	"testing"
	"time"

	"go-wind-admin/app/admin/service/internal/adminscope"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmassignment"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmmemberscope"
)

// TestScheduledAdd 预约增设只从约定时刻起覆盖本账套，截止于当地午夜。
func TestScheduledAdd(t *testing.T) {
	f := prepare(t, memory(t))
	f.apply(t, f.in, nil)
	in := f.in
	rows, err := adminscope.Timeline(f.ctx, f.db, in.Actor.TenantID, in.Now)
	expect(t, err, nil)
	// 实际管理时段由完整平台身份、授权和分配共同证明。
	if len(rows) != 2 || rows[1].UserID != in.Target.ID || !rows[1].Start.Equal(in.From) || !rows[1].End.Equal(in.Until) {
		t.Fatalf("预约管理时段错误 %+v", rows)
	}
	f.checkGrant(t)
}

// checkGrant 核实业务日、原授权复用和人员绑定，没有创建任何新能力。
func (f fixture) checkGrant(t *testing.T) {
	t.Helper()
	db, ctx := f.db, f.ctx
	g := db.HcmGrant.Query().OnlyX(ctx)
	a := db.HcmAssignment.Query().Where(hcmassignment.MembershipID(int64(f.in.Target.MembershipID))).OnlyX(ctx)
	s := db.HcmMemberScope.Query().Where(hcmmemberscope.AssignmentID(a.ID)).OnlyX(ctx)
	// 截止前一刻的当地日期仍与生效日相同。
	day := f.in.Now.Format(time.DateOnly)
	if a.BindingID == nil || *a.BindingID != f.in.Target.BindingID || a.AssignedBy != int64(f.in.Actor.UserID) ||
		s.GrantID != g.ID || s.DateFrom.Format(time.DateOnly) != day || s.DateTo.Format(time.DateOnly) != day ||
		s.ScopeKind != "BOOK" || s.IncludeChildren || s.GroupKey != nil || s.Reason != f.in.Reason || a.Reason != f.in.Reason {
		t.Fatal("人员、授权或业务日未精确对应")
	}
}
