// 测试角色从无权草稿到归档的全流程，旧权限和旧预览都不能复活。
package roles

import (
	"crypto/rand"
	"go-wind-admin/app/admin/service/internal/data/ent/membershiprole"
	"go-wind-admin/app/admin/service/internal/data/ent/role"
	"go-wind-admin/pkg/entgo/viewer"
	"testing"
)

// grantAdmin 受控设置当前企业管理成员。
func grantAdmin(t *testing.T, s *Store, a Actor) {
	ctx := viewer.NewSystemViewerContext(t.Context())
	r := s.client.Role.Query().Where(role.TenantID(a.TenantID), role.Code("platform:admin")).OnlyX(ctx)
	s.client.MembershipRole.Create().SetTenantID(a.TenantID).SetRoleID(r.ID).SetMembershipID(a.MembershipID).
		SetIsPrimary(true).SetStatus(membershiprole.StatusActive).SaveX(ctx)
}

// createInput 生成每次独立的角色请求。
func createInput(name string) Change {
	return Change{Action: "CREATE", Name: name, Description: "独立办理", RequestKey: rand.Text()}
}

// submit 同一业务请求先预览，再携带摘要对应的控制版本提交。
func submit(t *testing.T, s *Store, a Actor, c Change) Row {
	t.Helper()
	impact, err := s.Preview(t.Context(), a, c)
	expect(t, err, nil)
	c.GuardVersion = impact.GuardVersion
	row, err := s.Change(t.Context(), a, c)
	expect(t, err, nil)
	return row
}

// TestRolePreview 验证预览不写业务行、修改后必须重做、重启后同键回读。
func TestRolePreview(t *testing.T) {
	s := newTestStore(t)
	a := makeActor(t, s)
	c := createInput("店长")
	p, err := s.Preview(t.Context(), a, c)
	expect(t, err, nil)
	// 检查预览未写入扩展且可以确认。
	if s.client.HcmRoleProfile.Query().CountX(t.Context()) != 4 || p.GuardVersion == 0 {
		t.Fatal("预览提前落库或无版本")
	}
	c.GuardVersion = p.GuardVersion
	changed := c
	changed.Description = "改变内容"
	_, err = s.Change(t.Context(), a, changed)
	expect(t, err, ErrConflict)
	checkReplay(t, s, a, c)
}

// checkReplay 成功受理后即使服务重建也可回读原结果。
func checkReplay(t *testing.T, s *Store, a Actor, c Change) {
	changed := c
	changed.Description = "改变内容"
	first, err := s.Change(t.Context(), a, c)
	expect(t, err, nil)
	replay, err := New(s.client).Change(t.Context(), a, c)
	expect(t, err, nil)
	// 重试必须得到原受理标识。
	if first != replay || first.ID == 0 || first.State != "DRAFT" {
		t.Fatal("重试受理结果不一致")
	}
	_, err = s.Change(t.Context(), a, changed)
	expect(t, err, ErrConflict)
}

// TestRoleNames 规范名称拒绝重名，同名在不同企业独立。
func TestRoleNames(t *testing.T) {
	s := newTestStore(t)
	a, b := makeActor(t, s), makeActor(t, s)
	submit(t, s, a, createInput("Store 店长"))
	_, err := s.Preview(t.Context(), a, createInput(" sTore店 长"))
	expect(t, err, ErrConflict)
	submit(t, s, b, createInput(" sTore店 长"))
	_, err = s.Preview(t.Context(), a, createInput("hR专员"))
	expect(t, err, ErrConflict)
	_, err = s.Preview(t.Context(), a, createInput("   "))
	expect(t, err, ErrInvalid)
}

// TestRoleLifecycle 预设不可停用，普通角色改名不改变标识，归档后拒绝操作。
func TestRoleLifecycle(t *testing.T) {
	s := newTestStore(t)
	a := makeActor(t, s)
	rows, _, err := s.List(t.Context(), a, Filter{})
	expect(t, err, nil)
	_, err = s.Preview(t.Context(), a, nextAction(rows[0], "DISABLE"))
	expect(t, err, ErrForbidden)
	first := submit(t, s, a, createInput("财务"))
	edit := nextAction(first, "EDIT")
	edit.Name = "财务人员"
	row := submit(t, s, a, edit)
	// 修改角色名只递增版本。
	if row.Version != 2 || row.Name != edit.Name || row.Code != first.Code {
		t.Fatal("改名版本错误")
	}
	row = submit(t, s, a, nextAction(row, "ENABLE"))
	row = submit(t, s, a, nextAction(row, "DISABLE"))
	row = submit(t, s, a, nextAction(row, "ARCHIVE"))
	_, err = s.Preview(t.Context(), a, nextAction(row, "ENABLE"))
	expect(t, err, ErrConflict)
}

// nextAction 前端操作明确提交角色标识和期望版本。
func nextAction(row Row, action string) Change {
	return Change{ID: row.ID, Action: action, Name: row.Name, Description: row.Description,
		Reason: "分工调整", ExpectedVersion: row.Version, RequestKey: rand.Text()}
}
