// 退出时段与受影响的关系必须始终局限于指定账套和管理角色。
package adminwrite_test

import (
	"testing"
	"time"

	"go-wind-admin/app/admin/service/internal/accountdirectory"
	"go-wind-admin/app/admin/service/internal/adminscope"
	"go-wind-admin/app/admin/service/internal/adminwrite"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmassignment"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmmemberscope"
	"go-wind-admin/app/admin/service/internal/roles"
	"go-wind-admin/app/admin/service/internal/scopetest"
	"go-wind-admin/pkg/entgo/viewer"
)

// TestAdvanceHandover 接替人已生效后可提前撤下尚未到交接时刻的原管理人。
func TestAdvanceHandover(t *testing.T) {
	f := prepare(t, memory(t))
	f.apply(t, f.in, nil)
	f.apply(t, f.end("HANDOVER", f.in.From.Add(time.Hour)), nil)
	// 切换到接替人本人及其已经生效的新管理范围。
	prev, next := f.in.Actor, f.in.Target
	in := f.end("REMOVE", f.in.From)
	in.Now = in.From
	in.Actor.UserID, in.Actor.MembershipID = next.ID, next.MembershipID
	in.Target = accountdirectory.Row{ID: prev.UserID, MembershipID: prev.MembershipID, Status: "NORMAL"}
	f.ctx = viewer.WithMember(t.Context(), next.ID, prev.TenantID)
	f.apply(t, in, nil)
	f.apply(t, in, roles.ErrConflict)
	// 旧授权被正确截短，新管理员持续接管。
	rows, err := adminscope.Timeline(f.ctx, f.db, prev.TenantID, in.Now)
	expect(t, err, nil)
	if len(rows) != 1 || rows[0].UserID != next.ID || !rows[0].End.Equal(f.in.Until) {
		t.Fatal(rows)
	}
}

// TestFutureCancelDoesNotBlock 预约在起点前已确定撤销，尚未到撤销时刻也不应阻止新申请。
func TestFutureCancelDoesNotBlock(t *testing.T) {
	f := prepare(t, memory(t))
	f.apply(t, f.in, nil)
	at := f.in.From.Add(-time.Minute)
	f.apply(t, f.end("REMOVE", at), nil)
	f.apply(t, f.in, nil)
	// 原预约的撤销依据留存，后续操作不得再改动。
	f.apply(t, f.end("REMOVE", f.in.Now), nil)
	prev := f.db.HcmAssignment.Query().Where(hcmassignment.RevokedAt(at)).OnlyX(f.ctx)
	if prev.Version != 2 {
		t.Fatal("已撤销预约被重复修改")
	}
}

// TestRemoveFutureGap 原管理员提前到期时，不能撤掉独自承担后续时段的预约管理员。
func TestRemoveFutureGap(t *testing.T) {
	f := prepare(t, memory(t))
	f.db.HcmAssignment.Update().SetValidUntil(f.in.From).ExecX(f.ctx)
	f.apply(t, f.in, nil)
	f.apply(t, f.end("REMOVE", f.in.Now), adminwrite.ErrGap)
	// 撤销失败必须保留原来的预约。
	f.checkGrant(t)
}

// TestRemoveIsolation 同成员关联另一账套和另一角色，撤销仅限请求范围。
func TestRemoveIsolation(t *testing.T) {
	f := prepare(t, memory(t))
	f.apply(t, f.in, nil)
	other := f.otherBook(t)
	extra := f.otherRole(t)
	f.apply(t, f.end("REMOVE", f.in.Now), nil)
	f.closed(t, f.in.Target.MembershipID, f.in.Now)
	// 另一角色和另一账套的原分配必须保持不变。
	db, ctx := f.db, f.ctx
	if db.HcmAssignment.GetX(ctx, extra).Version != 1 || db.HcmMemberScope.Query().Where(hcmmemberscope.BookID(other)).OnlyX(ctx).Version != 1 {
		t.Fatal("撤销影响了其他授权")
	}
	rows, err := adminscope.Timeline(ctx, db, f.in.Actor.TenantID, f.in.Now)
	expect(t, err, nil)
	if len(rows) != 2 || rows[1].UserID != f.in.Target.ID {
		t.Fatal("另一账套的管理资格被撤下")
	}
}

// otherBook 为接替人补另一账套的独立管理分配，复用同一个平台管理角色关联。
func (f fixture) otherBook(t *testing.T) int64 {
	a, u := f.in.Actor, f.in.Target
	b := scopetest.Grant(t, f.db, scopetest.Principal{Tenant: a.TenantID, User: u.ID, Member: u.MembershipID})
	// 确保时段稳定且固定到该自然人绑定。
	f.db.HcmAssignment.Update().Where(hcmassignment.BookID(b)).SetBindingID(u.BindingID).ExecX(f.ctx)
	return b
}

// otherRole 同账套的独立普通角色必须保留。
func (f fixture) otherRole(t *testing.T) int64 {
	ctx := viewer.NewSystemViewerContext(t.Context())
	a, u := f.in.Actor, f.in.Target
	r := f.db.Role.Create().SetTenantID(a.TenantID).SetName("其他角色").SetCode("hcm:other").SetType("TENANT").SaveX(ctx)
	f.db.HcmRoleProfile.Create().SetID(int64(r.ID)).SetTenantID(int64(a.TenantID)).SetNameKey("其他角色").ExecX(ctx)
	return f.db.HcmAssignment.Create().SetTenantID(int64(a.TenantID)).SetMembershipID(int64(u.MembershipID)).
		SetBookID(a.BookID).SetRoleID(int64(r.ID)).SetBindingID(u.BindingID).SetAssignedBy(int64(a.UserID)).
		SetReason("其他角色合成前提").SetValidFrom(f.in.Now).SetValidUntil(f.in.Until).SaveX(ctx).ID
}
