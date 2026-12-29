// 个人授权独立生效，选账与本人范围必须共同响应明确拒绝和失效。
package scopeproof

import (
	"context"
	"encoding/json"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/scopelimit"
	"testing"
	"time"
)

// TestPERPage0004Identity 账号、代次、企业及唯一成员同查，下一次仍需重验。
func TestPERPage0004Identity(t *testing.T) {
	f := setup(t)
	f.catalog("v1")
	f.direct(f.grant(f.role), "ALLOW")
	f.db.MembershipRole.Delete().ExecX(f.ctx)
	n := 0
	f.db.Intercept(ent.InterceptFunc(func(next ent.Querier) ent.Querier {
		return ent.QuerierFunc(func(ctx context.Context, q ent.Query) (ent.Value, error) {
			n++
			return next.Query(ctx, q)
		})
	}))
	// 身份和绑定同查，直授及角色分别核验。
	if s, err := principal(f.ctx, f.db, f.key); err != nil || s == nil || n > 3 {
		t.Fatalf("身份读取次数 %d，错误 %v", n, err)
	}
	f.key.Epoch++
	f.choices(0)
}

// TestPERPage0004Direct 仅直授的经办仍须校验目录，无有效分配时不应再查角色范围。
func TestPERPage0004Direct(t *testing.T) {
	f := setup(t)
	f.catalog("v1")
	f.direct(f.grant(f.role), "ALLOW")
	f.db.MembershipRole.Delete().ExecX(f.ctx)
	f.db.HcmAssignment.Delete().ExecX(f.ctx)
	// 安装拦截器前先清空实际角色和分配。
	reject := ent.InterceptFunc(func(next ent.Querier) ent.Querier {
		return ent.QuerierFunc(func(ctx context.Context, q ent.Query) (ent.Value, error) {
			t.Errorf("无角色分配仍查询 %T", q)
			return next.Query(ctx, q)
		})
	})
	f.db.HcmAssignment.Intercept(reject)
	f.db.HcmGrant.Intercept(reject)
	f.db.HcmMemberScope.Intercept(reject)
	f.db.RolePermission.Intercept(reject)
	f.choices(1)
}

// direct 使用同一事项的核准平台能力，但不建立任何个人角色投影。
func (f *fixture) direct(gid int64, effect string) *ent.HcmDirectGrant {
	g := f.db.HcmGrant.GetX(f.ctx, gid)
	x := scopelimit.Object{Kind: "STORE", Key: "st1", Group: "w1", Source: "v1"}
	b, err := json.Marshal([]scopelimit.Object{x})
	if err != nil {
		f.t.Fatal(err)
	}
	// 审批覆盖一天，范围仍止于实际失效时刻。
	k := f.key
	return f.db.HcmDirectGrant.Create().SetTenantID(int64(k.TenantID)).SetBookID(f.book).SetAssignedBy(7).
		SetUserID(int64(k.UserID)).SetMembershipID(int64(k.MembershipID)).SetBindingID(f.bind).SetEffect(effect).
		SetValidFrom(k.At).SetValidUntil(k.At.Add(time.Hour)).SetDateFrom(k.At).SetDateTo(k.At.AddDate(0, 0, 2)).
		SetItemID("see").SetObjectID("east").SetSourceVersion("v1").SetScopeKind(x.Kind).SetScopeKey(x.Key).SetGroupKey(x.Group).
		SetResourceCode(g.ResourceCode).SetActionCode(g.ActionCode).SetReason("临时负责东店").SetMenuEnabled(true).
		SetPermissionID(g.PermissionID).SetMenuID(g.MenuID).SetFieldPolicy(g.FieldPolicy).SetStateSet(g.StateSet).SetCeiling(b).SaveX(f.ctx)
}

// TestDirectWithoutRole 无角色人员可以在授权时刻进入对应业务账套，截止时不再出现。
func TestDirectWithoutRole(t *testing.T) {
	f := setup(t)
	f.catalog("v1")
	g := f.grant(f.role)
	f.db.MembershipRole.Delete().ExecX(f.ctx)
	f.db.HcmAssignment.Delete().ExecX(f.ctx)
	d := f.direct(g, "ALLOW")
	f.choices(1)
	r := f.expect(1)[0]
	if r.RoleID != 0 || r.ObjectID != "east" || r.RoleName != "个人直接授权" || !r.Until.Equal(d.ValidUntil) {
		t.Fatal("直授来源或时限有误")
	}
	// 生效之前和截止瞬间均不能凭直授进入账套。
	f.key.At = d.ValidFrom.Add(-time.Microsecond)
	f.choices(0)
	f.key.At = d.ValidUntil
	f.expect(0)
	f.choices(0)
}

// TestDirectDenial 相同营业对象的明确拒绝覆盖角色及直授，收回拒绝后独立授权仍有效。
func TestDirectDenial(t *testing.T) {
	f := setup(t)
	f.catalog("v1")
	g := f.grant(f.role)
	f.put(f.assignment, g, f.role).SetScopeKind("STORE").SetScopeKey("st1").SetGroupKey("w1").ExecX(f.ctx)
	d := f.direct(g, "DENY")
	f.expect(0)
	f.choices(0)
	f.direct(g, "ALLOW")
	f.expect(0)
	f.db.HcmDirectGrant.UpdateOneID(d.ID).SetRevokedAt(f.key.At).ExecX(f.ctx)
	f.expect(2)
	f.choices(1)
}

// TestDirectIsolation 身份关联换版、核准目录变动及平台菜单关闭均阻止原直授。
func TestDirectIsolation(t *testing.T) {
	f := setup(t)
	f.catalog("v1")
	g := f.grant(f.role)
	d := f.direct(g, "ALLOW")
	f.expect(1)
	f.catalog("v2")
	f.expect(0)
	f.catalog("v1")
	f.db.HcmDirectGrant.UpdateOneID(d.ID).SetBindingID(f.bind + 20).ExecX(f.ctx)
	f.choices(0)
	f.db.HcmDirectGrant.UpdateOneID(d.ID).SetBindingID(f.bind).SetMenuEnabled(false).ExecX(f.ctx)
	f.expect(0)
	f.choices(0)
}
