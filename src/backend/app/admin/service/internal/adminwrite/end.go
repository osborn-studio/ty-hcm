// 退出管理范围只关闭本账套预设分配及关联范围，不改动全局角色和共享授权。
package adminwrite

import (
	"context"

	"go-wind-admin/app/admin/service/internal/data/ent/hcmassignment"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmmemberscope"
	"go-wind-admin/app/admin/service/internal/data/ent/membershiprole"
	"go-wind-admin/app/admin/service/internal/grantbasis"
	"go-wind-admin/app/admin/service/internal/roles"
)

// remove 同一时间撤销当前和预约分配，原来更早的撤销时间不可后移。
func (c change) remove(ctx context.Context, member uint32) error {
	ids, err := c.assignments(member, c.From).Where(hcmassignment.BookID(c.Actor.BookID)).IDs(ctx)
	if err != nil {
		return err
	}
	// 准点交接只登记尚未预约撤销的自然到期分配，原始截止保持不变。
	if len(ids) == 0 && c.Action == "HANDOVER" {
		ids, err = c.assignments(member, c.Now).Where(hcmassignment.BookID(c.Actor.BookID),
			hcmassignment.ValidUntilEQ(c.From), hcmassignment.RevokedAtIsNil()).IDs(ctx)
		if err != nil {
			return err
		}
	}
	if len(ids) == 0 {
		return roles.ErrConflict
	}
	if err = c.close(ctx, ids); err != nil {
		return err
	}
	return c.endLink(ctx, member)
}

// close 按已锁定账套和受保护角色成批撤销并保留原始时段、身份与依据。
func (c change) close(ctx context.Context, ids []int64) error {
	err := c.tx.HcmMemberScope.Update().Where(hcmmemberscope.TenantID(int64(c.Actor.TenantID)),
		hcmmemberscope.BookID(c.Actor.BookID), hcmmemberscope.RoleID(int64(c.roleID)), hcmmemberscope.AssignmentIDIn(ids...),
		hcmmemberscope.ValidUntilGTE(c.From), hcmmemberscope.Or(hcmmemberscope.RevokedAtIsNil(), hcmmemberscope.RevokedAtGT(c.From))).
		SetRevokedAt(c.From).AddVersion(1).Exec(ctx)
	if err != nil {
		return err
	}
	// 只修改本次查询明确命中的分配。
	if err = c.tx.HcmAssignment.Update().Where(hcmassignment.IDIn(ids...)).SetRevokedAt(c.From).AddVersion(1).Exec(ctx); err != nil {
		return err
	}
	return (grantbasis.Ending{Tenant: int64(c.Actor.TenantID), Kind: grantbasis.Assignment, Rows: ids, At: c.From}).Close(ctx, c.tx)
}

// endLink 平台角色关联由多账套共用，其他账套仍需使用时必须保留原状。
func (c change) endLink(ctx context.Context, member uint32) error {
	needed, err := c.assignments(member, c.From).Where(hcmassignment.BookIDNEQ(c.Actor.BookID)).Exist(ctx)
	if err != nil || needed {
		return err
	}
	// 预约撤销在生效前保留关联，不得覆盖既有更早的关联截止。
	q := c.tx.MembershipRole.Update().Where(membershiprole.TenantID(c.Actor.TenantID), membershiprole.MembershipID(member),
		membershiprole.RoleID(c.roleID), membershiprole.DeletedAtIsNil(),
		membershiprole.Or(membershiprole.EndAtIsNil(), membershiprole.EndAtGT(c.From))).SetEndAt(c.From)
	if c.From.Equal(c.Now) {
		q.SetStatus(membershiprole.StatusDisabled)
	}
	return q.Exec(ctx)
}
