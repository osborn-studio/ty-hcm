// 将跨账套的管理入口拒绝与已核准分配的事务粒度分别核对。
package server_test

import (
	"context"
	"testing"
	"time"

	"go-wind-admin/app/admin/service/internal/assignmenttime"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmmemberscope"
	"go-wind-admin/app/admin/service/internal/data/ent/membership"
	"go-wind-admin/app/admin/service/internal/data/ent/membershiprole"
	// 复用原成员写入器和账号锁。
	"go-wind-admin/app/admin/service/internal/memberwrite"
	"go-wind-admin/app/admin/service/internal/roles"
	"go-wind-admin/pkg/entgo/viewer"
)

// TestHoloMembersOneBook 管理人不得使用原入口越界，事务层只修改指定账套。
func TestHoloMembersOneBook(t *testing.T) {
	c := newAllocationCase(t)
	m := c.hire(t, "m1")
	c.save(t, 0, choice("view", "a", "b"))
	c.save(t, m.id, choice("view", "a"))
	p := memberBooks(t, c, 0)
	c.call(t, c.path(m.id), nil, 404)
	// 在本地隔离模式内测试已核准事务，未为管理人增加跨账套操作能力。
	before := p.db.HcmMemberScope.GetX(p.ctx, p.scope)
	id := p.changeFirst(t, m.id, false)
	current := p.db.HcmMemberScope.Query().Where(hcmmemberscope.AssignmentID(id)).OnlyX(p.ctx)
	if current.ScopeKey != "S2" || current.BookID != p.original.BookID || id == p.original.ID {
		t.Fatal("第一账套范围未按要求变更")
	}
	p.assertSecondary(t, before, true)
	p.changeFirst(t, m.id, true)
	p.assertSecondary(t, before, false)
}

// changeFirst 复用原账号事务，为管理人和目标按固定顺序加锁。
func (p plannedMember) changeFirst(t *testing.T, uid uint32, revoke bool) int64 {
	t.Helper()
	a := p.original
	member := p.db.Membership.Query().Where(membership.UserID(uint32(a.AssignedBy))).OnlyIDX(p.ctx)
	epoch := p.db.HcmAccountEpoch.GetX(p.ctx, a.AssignedBy)
	actor := roles.Actor{TenantID: uint32(a.TenantID), BookID: a.BookID, UserID: uint32(a.AssignedBy), MembershipID: member, Admin: true, Epoch: epoch.Version}
	var id int64
	op := roles.AccountOperation{TargetID: uid, Write: true}
	// 仅作为事务层的合成核准输入，不经独立 HTTP 入口。
	op.Run = func(ctx context.Context, tx *ent.Tx, snap roles.AccountSnapshot) error {
		saved, err := p.updateFirst(viewer.NewSystemViewerContext(ctx), tx, snap, revoke)
		id = saved
		return err
	}
	ensure(t, roles.New(p.db).WithAccounts(p.ctx, actor, op))
	return id
}

// updateFirst 按原有核准范围选第二门店或撤销该账套的当前授权。
func (p plannedMember) updateFirst(ctx context.Context, tx *ent.Tx, snap roles.AccountSnapshot, revoke bool) (int64, error) {
	a := p.original
	in := memberwrite.Input{TenantID: a.TenantID, BookID: a.BookID, MembershipID: a.MembershipID, RoleID: a.RoleID,
		ActorID: a.AssignedBy, At: snap.Now, Revoke: revoke}
	if !revoke {
		prior, err := tx.HcmMemberScope.Query().Where(hcmmemberscope.AssignmentID(a.ID)).Only(ctx)
		if err != nil {
			return 0, err
		}
		in.From, in.Until, in.BindingID, in.Reason = snap.Now, a.ValidUntil, *a.BindingID, "改配第二门店"
		in.Scopes = []memberwrite.Scope{{GrantID: prior.GrantID, Kind: prior.ScopeKind, Key: "S2", Source: prior.SourceVersion, DateFrom: prior.DateFrom, DateTo: prior.DateTo}}
	}
	// 继续由原成员分配写入器维护平台唯一汇总。
	id, err := memberwrite.Apply(ctx, tx, in)
	if err != nil {
		return 0, err
	}
	return id, tx.HcmTenantGuard.UpdateOneID(a.TenantID).AddVersion(1).Exec(ctx)
}

// assertSecondary 复核另一账套原范围和投影，不允许用企业角色为已撤销账套授权。
func (p plannedMember) assertSecondary(t *testing.T, before *ent.HcmMemberScope, firstActive bool) {
	t.Helper()
	after := p.db.HcmMemberScope.GetX(p.ctx, before.ID)
	if after.Version != before.Version || after.RevokedAt != nil || after.AssignmentID != p.secondary || after.ScopeKey != before.ScopeKey {
		t.Fatal("其他账套成员范围被更改")
	}
	a := p.original
	query := p.db.MembershipRole.Query().Where(membershiprole.MembershipID(uint32(a.MembershipID)), membershiprole.RoleID(uint32(a.RoleID)))
	// 两个账套查询同一时刻、同一条成员角色记录。
	at := time.Now().UTC()
	if query.Clone().Where(assignmenttime.Current(at, a.BookID)).ExistX(p.ctx) != firstActive {
		t.Fatal("第一账套投影与实际分配不一致")
	}
	if !query.Where(assignmenttime.Current(at, after.BookID)).ExistX(p.ctx) {
		t.Fatal("第二账套有效角色丢失")
	}
}
