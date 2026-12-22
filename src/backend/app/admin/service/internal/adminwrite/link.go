// 管理员平台关联为成员与角色唯一行，重办复用关联，保留历次分配。
package adminwrite

import (
	"context"
	"time"

	"entgo.io/ent/dialect/sql"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmassignment"
	"go-wind-admin/app/admin/service/internal/data/ent/membershiprole"
	"go-wind-admin/app/admin/service/internal/data/ent/predicate"
	"go-wind-admin/app/admin/service/internal/roles"
)

// link 预约以开始时刻限制启用关系，只更新原关联，不复活已删除的关系。
func (c change) link(ctx context.Context) error {
	row, err := c.tx.MembershipRole.Query().Where(membershiprole.TenantID(c.Actor.TenantID),
		membershiprole.MembershipID(c.Target.MembershipID), membershiprole.RoleID(c.roleID)).Only(ctx)
	// 首次增设只建一条非主角色关联。
	if ent.IsNotFound(err) {
		return c.tx.MembershipRole.Create().SetTenantID(c.Actor.TenantID).SetMembershipID(c.Target.MembershipID).
			SetRoleID(c.roleID).SetAssignedAt(c.Now).SetAssignedBy(c.Actor.UserID).SetStatus(membershiprole.StatusActive).
			SetStartAt(c.From).SetEndAt(c.Until).Exec(ctx)
	}
	if err != nil {
		return err
	}
	if row.DeletedAt != nil {
		return roles.ErrConflict
	}
	// 历史申请已经全部到期或撤销，重新申请只使用本次明确时段。
	return c.tx.MembershipRole.UpdateOneID(row.ID).SetAssignedAt(c.Now).SetAssignedBy(c.Actor.UserID).
		SetStatus(membershiprole.StatusActive).SetStartAt(c.From).SetEndAt(c.Until).Exec(ctx)
}

// conflict 仍有管理分配时不能再次增设，防止启用平台关联时带回旧权限。
func (c change) conflict(ctx context.Context) error {
	exists, err := c.assignments(c.Target.MembershipID, c.Now).Exist(ctx)
	if err != nil {
		return err
	}
	if exists {
		return roles.ErrConflict
	}
	return nil
}

// assignments 当前和将来仍有实际时段的管理分配，按平台唯一成员角色查询。
func (c change) assignments(member uint32, at time.Time) *ent.HcmAssignmentQuery {
	return c.tx.HcmAssignment.Query().Where(hcmassignment.TenantID(int64(c.Actor.TenantID)),
		hcmassignment.RoleID(int64(c.roleID)), hcmassignment.MembershipID(int64(member)),
		hcmassignment.ValidUntilGT(at), hcmassignment.Or(hcmassignment.RevokedAtIsNil(),
			hcmassignment.And(hcmassignment.RevokedAtGT(at), startsBeforeRevocation())))
}

// startsBeforeRevocation 未开始即撤销的预约为空时段，不占用新申请且不能再被修改。
func startsBeforeRevocation() predicate.HcmAssignment {
	return func(s *sql.Selector) {
		s.Where(sql.ColumnsLT(s.C(hcmassignment.FieldValidFrom), s.C(hcmassignment.FieldRevokedAt)))
	}
}
