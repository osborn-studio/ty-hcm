// 同一成员不同角色的原分配及审批影响必须单独计算。
package scopeview

import (
	"errors"
	"slices"
	"testing"

	"go-wind-admin/app/admin/service/internal/roles"
)

// TestBatchViews 同一批两角色核验各自上限、个人范围与在途引用。
func TestBatchViews(t *testing.T) {
	f := setup(t)
	first := f.q.RoleID
	g := f.grant(0)
	f.put(f.assign(5, f.q.At), g, 1).ExecX(f.ctx)
	f.pending(f.rule("approval", f.q.BookID).SaveX(f.ctx), f.q.BookID)
	// 第二个角色在相同账套同一事项选择另一对象。
	second := f.addSecondRole()
	f.q.RoleID = second
	g = f.grant(0)
	f.put(f.assign(5, f.q.At), g, 0).ExecX(f.ctx)
	// 批量视图不得因平台业务项共享而串用个人范围。
	f.q.MemberID, f.q.BindingID = 5, 105
	got, err := LoadBatch(f.ctx, f.db, f.q, []int64{second, first})
	if err != nil {
		t.Fatal(err)
	}
	f.assertRoles(got[first], got[second])
	f.q.BindingID++
	if got, err = LoadBatch(f.ctx, f.db, f.q, []int64{second, first}); !errors.Is(err, roles.ErrConflict) || got != nil {
		t.Fatal("应整体拒绝旧人员绑定")
	}
}

// addSecondRole 另一角色使用同企业已启用的独立配置。
func (f *fixture) addSecondRole() int64 {
	row := f.db.Role.Create().SetTenantID(1).SetType("TENANT").SetName("值班长").SetCode("alternate").SetStatus("ON").SaveX(f.ctx)
	id := int64(row.ID)
	f.db.HcmRoleProfile.Create().SetTenantID(1).SetID(id).SetNameKey("值班长").SetState("ENABLED").SetVersion(4).ExecX(f.ctx)
	return id
}

// assertRoles 任务、规则及个人范围在两个角色之间隔离。
func (f *fixture) assertRoles(a, b View) {
	f.t.Helper()
	if a.RoleName != "店长" || b.RoleName != "值班长" || !a.Assigned || !b.Assigned || a.Tasks != 1 || a.Rules != 1 || b.Tasks+b.Rules != 0 {
		f.t.Fatal("角色影响统计不正确")
	}
	if !slices.Equal(a.Items[0].Selected, []string{"east"}) || !slices.Equal(b.Items[0].Selected, []string{"west"}) {
		f.t.Fatal("个人范围在角色间串用")
	}
}
