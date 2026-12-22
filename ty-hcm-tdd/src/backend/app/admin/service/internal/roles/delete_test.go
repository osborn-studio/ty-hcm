// 按照企业角色的实际使用历史区分删除与归档。
package roles

import (
	"testing"
	"time"

	"go-wind-admin/app/admin/service/internal/data/ent/hcmevent"
	"go-wind-admin/app/admin/service/internal/data/ent/membershiprole"
	"go-wind-admin/pkg/entgo/viewer"
)

// TestEnterpriseDelete 首版无使用记录的草稿允许删除，删除后保留版本、受理和审计。
func TestEnterpriseDelete(t *testing.T) {
	s, a := enterpriseActor(t)
	ctx := viewer.NewSystemViewerContext(t.Context())
	r := submit(t, s, a, enterpriseCreate("空白草稿", "unused"))
	c := prepared(t, s, a, nextAction(r, "DELETE"))
	row, err := s.Change(ctx, a, c)
	expect(t, err, nil)
	// 服务重启后的同键重试返回相同回执。
	replay, err := New(s.client).Change(ctx, a, c)
	expect(t, err, nil)
	if row != replay || row.ID != r.ID || row.Code != r.Code || row.State != "DELETED" || row.Version != r.Version+1 {
		t.Fatal("删除回执或重放结果不一致")
	}
	_, count, err := s.List(ctx, a, Filter{})
	expect(t, err, nil)
	if count != 4 || s.client.HcmEvent.Query().Where(hcmevent.EventCodeIn("ROLE_CREATE", "ROLE_DELETE")).CountX(ctx) != 2 {
		t.Fatal("已删除角色仍在列表或审计事件缺失")
	}
}

// TestEnterpriseHistory 已有版本历史的草稿可归档，已启用角色须先停用。
func TestEnterpriseHistory(t *testing.T) {
	s, a := enterpriseActor(t)
	r := submit(t, s, a, enterpriseCreate("历史角色", "history"))
	edit := nextAction(r, "EDIT")
	edit.Name = "原历史角色"
	r = submit(t, s, a, edit)
	// 历史身份不能丢弃。
	_, err := s.Preview(t.Context(), a, nextAction(r, "DELETE"))
	expect(t, err, ErrConflict)
	archived := submit(t, s, a, nextAction(r, "ARCHIVE"))
	if archived.State != "ARCHIVED" || archived.Code != r.Code || archived.ID != r.ID {
		t.Fatal("历史角色未保留稳定身份")
	}
	r = submit(t, s, a, enterpriseCreate("已启用", "used"))
	r = submit(t, s, a, nextAction(r, "ENABLE"))
	_, err = s.Preview(t.Context(), a, nextAction(r, "DELETE"))
	expect(t, err, ErrConflict)
}

// TestEnterprisePastLink 删除确认要重新检查已经结束的历史成员关系，归档后保留该历史。
func TestEnterprisePastLink(t *testing.T) {
	s, a := enterpriseActor(t)
	ctx := viewer.NewSystemViewerContext(t.Context())
	r := submit(t, s, a, enterpriseCreate("有历史成员", "member-history"))
	c := prepared(t, s, a, nextAction(r, "DELETE"))
	// 已结束关联不计入活跃人数，但会阻止删除。
	link := s.client.MembershipRole.Create().SetTenantID(a.TenantID).SetRoleID(r.ID).SetMembershipID(a.MembershipID).
		SetEndAt(time.Now().Add(-time.Minute)).SetStatus(membershiprole.StatusExpired).SaveX(ctx)
	_, err := s.Change(ctx, a, c)
	expect(t, err, ErrConflict)
	submit(t, s, a, nextAction(r, "ARCHIVE"))
	if s.client.MembershipRole.GetX(ctx, link.ID).Status != membershiprole.StatusExpired {
		t.Fatal("归档改写了历史关联")
	}
}

// TestEnterprisePendingLink 通用角色预约也计入影响，停用撤销投影，重新启用不得复活原分配。
func TestEnterprisePendingLink(t *testing.T) {
	s, a := enterpriseActor(t)
	ctx := viewer.NewSystemViewerContext(t.Context())
	r := submit(t, s, a, enterpriseCreate("待分配", "planned"))
	link := s.client.MembershipRole.Create().SetTenantID(a.TenantID).SetRoleID(r.ID).SetMembershipID(a.MembershipID).
		SetStartAt(time.Now().Add(time.Hour)).SetStatus(membershiprole.StatusPending).SaveX(ctx)
	_, err := s.Preview(ctx, a, nextAction(r, "ARCHIVE"))
	expect(t, err, ErrConflict)
	// 预览必须算上未到生效时间的通用关联。
	r = submit(t, s, a, nextAction(r, "ENABLE"))
	impact, err := s.Preview(ctx, a, nextAction(r, "DISABLE"))
	expect(t, err, nil)
	if impact.Members != 1 {
		t.Fatal("预约成员未计入停用影响")
	}
	r = submit(t, s, a, nextAction(r, "DISABLE"))
	submit(t, s, a, nextAction(r, "ENABLE"))
	if s.client.MembershipRole.GetX(ctx, link.ID).Status != membershiprole.StatusDisabled {
		t.Fatal("已撤下的成员关系在复启时恢复")
	}
}
