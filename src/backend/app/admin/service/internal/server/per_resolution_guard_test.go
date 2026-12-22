// 验证原审批链、实际占用和全局身份清退的边界。
package server_test

import (
	"go-wind-admin/app/admin/service/internal/adminscope"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmcase"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmdirectgrant"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperperson"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmpersonbinding"
	"go-wind-admin/pkg/entgo/viewer"
	"testing"
	"time"
)

// TestPERResolutionLastAdmin 先验证真实覆盖，再尝试撤去全账唯一管理员。
func TestPERResolutionLastAdmin(t *testing.T) {
	a, pair := mergePair(t)
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	p := db.HcmPerPerson.Query().Where(hcmperperson.PersonNo("P0007")).OnlyX(ctx)
	admin := db.HcmAssignment.Query().OnlyX(ctx)
	link := db.HcmPersonBinding.Create().SetUserID(admin.AssignedBy).SetPersonKey(p.PersonKey).
		SetBoundAt(time.Now().Add(-time.Minute)).SetEvidenceRef("synthetic-admin").SaveX(ctx)
	db.HcmAssignment.UpdateOne(admin).SetBindingID(link.ID).ExecX(ctx)
	// 未建立真实资格链时用例不能算通过。
	windows, err := adminscope.Timeline(ctx, db, 1, time.Now())
	ensure(t, err)
	if len(windows) == 0 {
		t.Fatal("未建立管理覆盖")
	}
	a.reader.call(t, resolutionPath+"create", a.resolutionSource(t, "MERGE", pair), 409)
	if db.HcmAssignment.GetX(ctx, admin.ID).RevokedAt != nil || db.HcmPersonBinding.GetX(ctx, link.ID).EndedAt != nil {
		t.Fatal("末位被清退")
	}
}

// TestPERResolutionEvidence 既有占用必须出现在清单，纠错只能另开单据。
func TestPERResolutionEvidence(t *testing.T) {
	a, pair := mergePair(t)
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	old := db.HcmPerPerson.Query().Where(hcmperperson.PersonNo("P0007")).OnlyX(ctx)
	origin := db.HcmRevision.GetX(ctx, old.RevisionID)
	got := a.resolveApply(t, a.resolutionSource(t, "MERGE", pair))
	if db.HcmCase.Query().Where(hcmcase.CorrectionOfID(origin.CaseID)).CountX(ctx) != 1 {
		t.Fatal("更正单未关联原单")
	}
	// 不把原入职批准改成新批准。
	if db.HcmRevision.GetX(ctx, origin.ID).Version != origin.Version || sizeOf(got["resolutionItems"]) < 6 {
		t.Fatal("缺占用或改写批准")
	}
}

// TestPERResolutionDeny 适用的拒绝不因换人而消失。
func TestPERResolutionDeny(t *testing.T) {
	a, pair := mergePair(t)
	_, id := a.bindOrigin(t)
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	g := db.HcmDirectGrant.Query().Where(hcmdirectgrant.UserID(id), hcmdirectgrant.ItemID("per.roster")).OnlyX(ctx)
	db.HcmDirectGrant.UpdateOne(g).SetEffect("DENY").ExecX(ctx)
	a.reader.call(t, resolutionPath+"create", a.resolutionSource(t, "MERGE", pair), 409)
	if db.HcmDirectGrant.GetX(ctx, g.ID).RevokedAt != nil || db.HcmPersonBinding.Query().Where(hcmpersonbinding.UserID(id)).OnlyX(ctx).EndedAt != nil {
		t.Fatal("绕过拒绝")
	}
}

// TestPERResolutionCrossTenant 其他企业的成员关系未核清时禁止操作全局绑定。
func TestPERResolutionCrossTenant(t *testing.T) {
	a, pair := mergePair(t)
	_, id := a.bindOrigin(t)
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	db.Membership.Create().SetTenantID(2).SetUserID(uint32(id)).SetStatus("ACTIVE").ExecX(ctx)
	a.reader.call(t, resolutionPath+"create", a.resolutionSource(t, "MERGE", pair), 409)
	if db.HcmPersonBinding.Query().Where(hcmpersonbinding.UserID(id)).OnlyX(ctx).EndedAt != nil {
		t.Fatal("跨企业误解绑")
	}
}

// TestPERResolutionFuture 尚未生效的授权和委托也要清退。
func TestPERResolutionFuture(t *testing.T) {
	a, pair := mergePair(t)
	client, id := a.bindOrigin(t)
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	g := db.HcmDirectGrant.Query().Where(hcmdirectgrant.UserID(id), hcmdirectgrant.ItemID("per.roster")).OnlyX(ctx)
	db.HcmDirectGrant.UpdateOne(g).SetValidFrom(time.Now().Add(time.Hour)).ExecX(ctx)
	d := a.futureResolutionDelegate(t, id)
	// 在身份失效前取得能用的刷新凭据。
	client.token = ""
	tokens := client.call(t, "login", client.login, 200)
	a.resolveApply(t, a.resolutionSource(t, "MERGE", pair))
	client.call(t, "refresh-token", object{"refresh_token": tokens["refresh_token"], "grant_type": "refresh_token"}, 401)
	if db.HcmDirectGrant.GetX(ctx, g.ID).RevokedAt == nil || db.HcmDelegation.GetX(ctx, d).RevokedAt == nil {
		t.Fatal("未终止预约")
	}
}

// futureResolutionDelegate 以两份真实的有效关联建立后续审批代理。
func (a *termEnv) futureResolutionDelegate(t *testing.T, id int64) int64 {
	t.Helper()
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	p := db.HcmDirectGrant.Query().Where(hcmdirectgrant.UserID(id), hcmdirectgrant.ItemID("per.roster")).OnlyX(ctx)
	d := db.HcmDirectGrant.Query().Where(hcmdirectgrant.ItemID("per.term_approve")).OnlyX(ctx)
	return db.HcmDelegation.Create().SetTenantID(1).SetBookID(a.book.ID).SetPrincipalMemberID(p.MembershipID).
		SetPrincipalBindingID(p.BindingID).SetDelegateMemberID(d.MembershipID).SetDelegateBindingID(d.BindingID).
		SetBusinessCode("PER").SetNodeCode("approve").SetScopeSpec([]byte(`["a"]`)).SetSourceKey("hr-worker").SetSourceVersion("1").
		SetApprovedRef("per-future").SetValidFrom(time.Now().Add(time.Hour)).SetValidUntil(time.Now().Add(2 * time.Hour)).SaveX(ctx).ID
}
