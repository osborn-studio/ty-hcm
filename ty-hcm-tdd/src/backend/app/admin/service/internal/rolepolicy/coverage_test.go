// 同一平台权限在多个账套间共享，但撤销及个人范围仍以所属账套为准。
package rolepolicy

import (
	"errors"
	"slices"
	"strconv"
	"testing"
	"time"

	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmgrant"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmmemberscope"
	"go-wind-admin/app/admin/service/internal/data/ent/rolepermission"
	"go-wind-admin/app/admin/service/internal/roles"
	"go-wind-admin/app/admin/service/internal/scopecatalog"
)

// splitBooks 同一动作在第二本账套按另一份授权版本处理。
func (f *fixture) splitBooks() scopecatalog.Catalog {
	second := f.tx.HcmBook.Create().SetTenantID(int64(f.q.TenantID)).SetCode("OTHER").SetName("第二账套").
		SetTimeZone("Asia/Shanghai").SetStatus("ENABLED").SaveX(f.ctx)
	other := f.cat
	other.Version, other.BookID = "v2", strconv.FormatInt(second.ID, 10)
	f.q.BookIDs = append(f.q.BookIDs, second.ID)
	f.publish(f.cat, other)
	// 独立版本，同一事项编号和动作。
	r := f.rules[0]
	r.BookID, r.SourceVersion, r.ObjectIDs = second.ID, other.Version, []string{"west"}
	f.apply(append(slices.Clone(f.rules), r))
	return other
}

// TestPolicyBookIsolation 未获核准的账套保留原授权，不得因修改另一账套而撤下共享投影。
func TestPolicyBookIsolation(t *testing.T) {
	f := setup(t, "hcm:employee")
	other := f.splitBooks()
	initial := f.read()
	if len(initial.Current) != 3 || len(initial.Catalogs) != 2 {
		t.Fatal("账套丢失")
	}
	f.publish(f.cat)
	f.apply(nil)
	f.projection(rolepermission.StatusOn)
	// 原核准恢复后仅剩第二套一项，最后一项撤销后才可关闭投影。
	f.publish(f.cat, other)
	v := f.read()
	if len(v.Current) != 1 || v.Current[0].BookID != f.q.BookIDs[1] || v.Current[0].SourceVersion != "v2" {
		t.Fatal("跨账套覆盖")
	}
	f.apply(nil)
	f.projection(rolepermission.StatusOff)
}

// projection 按查看权限回读平台级开关。
func (f *fixture) projection(want rolepermission.Status) {
	f.t.Helper()
	g := f.tx.HcmGrant.Query().Where(hcmgrant.ActionCode("view")).FirstX(f.ctx)
	p := f.tx.RolePermission.Query().Where(rolepermission.RoleID(f.q.RoleID), rolepermission.PermissionID(uint32(g.PermissionID))).OnlyX(f.ctx)
	if p.Status == nil || *p.Status != want {
		f.t.Fatal("投影越过账套边界")
	}
}

// TestPolicyFingerprint 目录和账套顺序不能改变快照，目录内容改变必须重新预览。
func TestPolicyFingerprint(t *testing.T) {
	f := setup(t, "hcm:hr")
	other := f.splitBooks()
	before := f.read()
	slices.Reverse(f.q.BookIDs)
	slices.Reverse(other.Items)
	slices.Reverse(other.Items[0].Objects)
	f.publish(other, f.cat)
	if f.read().Fingerprint != before.Fingerprint {
		t.Fatal("仅顺序变化导致预览失效")
	}
	// 即使稳定编号和目录版本相同，原完整对象的条件也不能被替换。
	other.Items[0].Objects[0].Key = "different"
	f.publish(other, f.cat)
	if f.read().Fingerprint == before.Fingerprint {
		t.Fatal("真实条件变化未被识别")
	}
}

// grant 当前角色的指定业务动作。
func (f *fixture) grant() *ent.HcmGrant {
	return f.tx.HcmGrant.Query().Where(hcmgrant.RoleID(int64(f.q.RoleID)), hcmgrant.Effect("ALLOW"),
		hcmgrant.ActionCode("view"), hcmgrant.RevokedAtIsNil()).OnlyX(f.ctx)
}

// deny 明确拒绝东店，允许模板被编辑不能消除拒绝。
func (f *fixture) deny(g *ent.HcmGrant) *ent.HcmGrant {
	return f.tx.HcmGrant.Create().SetTenantID(g.TenantID).SetBookID(g.BookID).SetRoleID(g.RoleID).SetPermissionID(g.PermissionID).
		SetMenuID(g.MenuID).SetEffect("DENY").SetMenuEnabled(false).SetRuleKey("deny-view").SetResourceCode(g.ResourceCode).
		SetActionCode(g.ActionCode).SetValidFrom(g.ValidFrom).SetValidUntil(g.ValidUntil).SetStateSet(g.StateSet).
		SetFieldPolicy(g.FieldPolicy).SetCeiling(g.Ceiling).SetReason("个人拒绝样例").SaveX(f.ctx)
}

// assigned 西店的预约授权仅在既有日期和工资组内生效。
func (f *fixture) assigned(g *ent.HcmGrant) *ent.HcmMemberScope {
	start, end := f.q.At.Add(time.Hour), f.q.At.Add(2*time.Hour)
	a := f.tx.HcmAssignment.Create().SetTenantID(g.TenantID).SetBookID(g.BookID).SetRoleID(g.RoleID).
		SetAssignedBy(int64(f.q.UserID)).SetMembershipID(101).SetValidFrom(start).SetValidUntil(end).SetReason("预约分配").SaveX(f.ctx)
	return f.tx.HcmMemberScope.Create().SetTenantID(g.TenantID).SetBookID(g.BookID).SetRoleID(g.RoleID).SetAssignmentID(a.ID).
		SetGrantID(g.ID).SetSourceVersion("v1").SetScopeKind("STORE").SetScopeKey("2").SetGroupKey("g").SetDateFrom(start).
		SetDateTo(end.AddDate(0, 0, 2)).SetValidFrom(start).SetValidUntil(end).SetReason("个人选择").SaveX(f.ctx)
}

// TestPolicyPersonal 模板收窄和再次扩大不恢复个人未选范围，拒绝不会被复制或撤销。
func TestPolicyPersonal(t *testing.T) {
	f := setup(t, "hcm:management")
	f.apply(f.rules[:1])
	denied := f.deny(f.grant())
	both := f.rules[0]
	both.ObjectIDs = []string{"east", "west"}
	f.apply([]Rule{both})
	c := f.read().Copyable
	if len(c) != 1 || !slices.Equal(c[0].ObjectIDs, []string{"west"}) {
		t.Fatal("复制包含拒绝", c)
	}
	// 加入个人范围以后，同一角色版本也须重新预览。
	before := f.read().Fingerprint
	original := f.assigned(f.grant())
	if f.read().Fingerprint == before {
		t.Fatal("个人范围变化后仍沿用原快照")
	}
	f.revise(both, original)
	if d := f.tx.HcmGrant.GetX(f.ctx, denied.ID); d.RevokedAt != nil || d.Version != denied.Version {
		t.Fatal("误改拒绝")
	}
}

// revise 两次修订后核对完整条件。
func (f *fixture) revise(both Rule, original *ent.HcmMemberScope) {
	f.t.Helper()
	west := both
	west.ObjectIDs = []string{"west"}
	f.apply([]Rule{west})
	f.apply([]Rule{both})
	r := f.tx.HcmMemberScope.Query().Where(hcmmemberscope.AssignmentID(original.AssignmentID), hcmmemberscope.RevokedAtIsNil()).OnlyX(f.ctx)
	if r.ScopeKey != "2" || r.GroupKey == nil || *r.GroupKey != "g" || r.GrantID != f.grant().ID ||
		!r.ValidFrom.Equal(original.ValidFrom) || !r.ValidUntil.Equal(original.ValidUntil) {
		f.t.Fatal("预约或个人条件被扩大")
	}
}

// TestPolicyProjectionDenial 平台投影明确拒绝时不能通过修订重新开启。
func TestPolicyProjectionDenial(t *testing.T) {
	f := setup(t, "hcm:hr")
	f.apply(f.rules)
	f.apply(nil)
	f.tx.RolePermission.Update().Where(rolepermission.RoleID(f.q.RoleID)).SetEffect(rolepermission.EffectDeny).ExecX(f.ctx)
	if _, err := Check(f.ctx, f.tx, f.q, f.rules); !errors.Is(err, roles.ErrForbidden) {
		t.Fatal("拒绝投影进入可授候选", err)
	}
}
