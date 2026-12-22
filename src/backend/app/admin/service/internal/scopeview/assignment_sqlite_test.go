// 管理端对预约区间、成员隔离和业务日期的回读。
package scopeview

import (
	"slices"
	"testing"
	"time"

	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/roles"
)

// assign 准备独立的成员分配，预约时段也应可编辑或撤销。
func (f *fixture) assign(member int64, from time.Time) *ent.HcmAssignment {
	return f.db.HcmAssignment.Create().SetTenantID(f.q.TenantID).SetBookID(f.q.BookID).SetRoleID(f.q.RoleID).
		SetAssignedBy(6).SetMembershipID(member).SetBindingID(100 + member).SetReason("核准门店事项").
		SetValidFrom(from).SetValidUntil(from.Add(24 * time.Hour)).SaveX(f.ctx)
}

// put 业务日期固定为历史月份，不可误套配置日期或当前日期。
func (f *fixture) put(a *ent.HcmAssignment, g *ent.HcmGrant, index int) *ent.HcmMemberScopeCreate {
	o := f.q.Catalog.Items[0].Objects[index]
	start := f.q.At.AddDate(0, -1, 0)
	b := f.db.HcmMemberScope.Create().SetTenantID(a.TenantID).SetBookID(a.BookID).SetAssignmentID(a.ID).
		SetGrantID(g.ID).SetRoleID(a.RoleID).SetScopeKind(o.Kind).SetScopeKey(o.Key).SetSourceVersion("v1").
		SetDateFrom(start).SetDateTo(f.q.At.AddDate(0, 0, -1)).SetValidFrom(a.ValidFrom).SetValidUntil(a.ValidUntil).SetReason("核准历史回读")
	if o.Group != "" {
		b.SetGroupKey(o.Group)
	}
	return b
}

// TestScopeViewMember 两名同角色不同门店成员，共用上限但不可混合个人范围。
func TestScopeViewMember(t *testing.T) {
	f := setup(t)
	g := f.grant(0)
	a, b := f.assign(5, f.q.At.Add(3*time.Hour)), f.assign(7, f.q.At)
	f.put(a, g, 1).ExecX(f.ctx)
	f.put(b, g, 0).ExecX(f.ctx)
	// 角色回读列出影响对象，不默认指向任何成员。
	v := f.read(0)
	if v.Assigned || v.Members != 2 || !slices.Equal(v.AssignmentIDs, []int64{a.ID, b.ID}) || len(v.Items[0].Selected) != 0 {
		t.Fatal("角色影响汇总有误")
	}
	f.checkMember(a, "east")
	f.checkMember(b, "west")
	// 无分配的同行不继承两名店长的选择。
	if other := f.read(9); other.Assigned || len(other.AssignmentIDs) > 0 || len(other.Items[0].Selected) > 0 {
		t.Fatal("其他成员继承既有授权")
	}
}

// checkMember 核对成员、有效期、日期和使用同一上限的不同对象。
func (f *fixture) checkMember(a *ent.HcmAssignment, want string) {
	f.t.Helper()
	v := f.read(a.MembershipID)
	if !v.Assigned || !slices.Equal(v.AssignmentIDs, []int64{a.ID}) || !v.From.Equal(a.ValidFrom) || !v.Until.Equal(a.ValidUntil) {
		f.t.Fatal("分配或有效期不匹配")
	}
	item := v.Items[0]
	if !slices.Equal(item.Selected, []string{want}) || item.DateFrom != "2025-12-01" || item.DateTo != "2025-12-31" {
		f.t.Fatal("成员对象或历史业务日期不匹配")
	}
}

// TestScopeViewTwoWindows 当前和预约段不能并成一个扩大范围的编辑操作。
func TestScopeViewTwoWindows(t *testing.T) {
	f := setup(t)
	first := f.assign(5, f.q.At)
	f.assign(5, first.ValidUntil)
	if v := f.read(0); v.Members != 1 || len(v.AssignmentIDs) != 2 {
		t.Fatal("成员未去重或分配段丢失")
	}
	f.q.MemberID = 5
	f.reject(roles.ErrConflict)
}

// TestScopeViewTwoPeriods 同一事项存在不同业务期间时应明确阻止有损编辑。
func TestScopeViewTwoPeriods(t *testing.T) {
	f := setup(t)
	g := f.grant(0)
	a := f.assign(5, f.q.At)
	f.put(a, g, 0).ExecX(f.ctx)
	f.put(a, g, 1).SetDateTo(f.q.At.AddDate(0, 0, -2)).ExecX(f.ctx)
	f.q.MemberID = 5
	f.reject(roles.ErrConflict)
}

// TestScopeViewMemberBoundary 撤销、过期、跨事项、错组或错核准版本均不得选中。
func TestScopeViewMemberBoundary(t *testing.T) {
	f := setup(t)
	view, approve := f.grant(0), f.grant(1)
	a := f.assign(5, f.q.At)
	f.put(a, view, 0).SetGroupKey("其他组").ExecX(f.ctx)
	f.put(a, view, 1).SetSourceVersion("v2").ExecX(f.ctx)
	f.put(a, approve, 1).ExecX(f.ctx)
	// 另一个事项的东店不能转为查看权限。
	v := f.read(5)
	if len(v.Items[0].Selected) != 0 || !slices.Equal(v.Items[1].Selected, []string{"east"}) {
		t.Fatal("跨事项或过期版本混入")
	}
	f.db.HcmMemberScope.Update().SetRevokedAt(f.q.At).ExecX(f.ctx)
	if len(f.read(5).Items[1].Selected) != 0 {
		t.Fatal("已撤销的范围仍被选中")
	}
	f.q.At = a.ValidUntil
	if expired := f.read(5); expired.Members != 0 || expired.Assigned {
		t.Fatal("到期分配仍参与汇总")
	}
}

// TestScopeViewOldIdentity 无法从旧人员分配初始化另一身份的范围。
func TestScopeViewOldIdentity(t *testing.T) {
	f := setup(t)
	f.assign(5, f.q.At)
	f.q.MemberID = 5
	f.q.BindingID = 106
	f.reject(roles.ErrConflict)
	f.q.BindingID = 105
	if !f.read(5).Assigned {
		t.Fatal("当前身份应允许查看")
	}
}
