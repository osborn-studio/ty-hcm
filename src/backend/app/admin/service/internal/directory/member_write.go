// 复用 Holo 的 MembershipOrgUnit、MembershipPosition 和 MembershipRole 批量维护。
// 按更新掩码计算差异，未修改的关联连同原编号与分配时间一并保留。
package directory

import (
	"context"

	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/membershiporgunit"
	"go-wind-admin/app/admin/service/internal/data/ent/membershipposition"
	"go-wind-admin/app/admin/service/internal/data/ent/membershiprole"
)

// updateLinks 由开户或编辑共用的外层事务统一提交。
func (e *userEdit) updateLinks(ctx context.Context, tx *ent.Tx) error {
	if e.changed("orgUnitIds", e.current.OrgUnitIds, e.Data.OrgUnitIds) {
		if err := e.replaceOrgs(ctx, tx); err != nil {
			return err
		}
	}
	if err := e.updatePositions(ctx, tx); err != nil {
		return err
	}
	// 只处理显式提交且已变更的角色。
	if e.changed("roleIds", e.current.RoleIds, e.Data.RoleIds) {
		return e.replaceRoles(ctx, tx)
	}
	return nil
}

// omittedIDs 保留待处理集合的稳定顺序，只列出另一集合中没有的编号。
func omittedIDs(source, other []uint32) []uint32 {
	known := make(map[uint32]bool, len(other))
	for _, id := range other {
		known[id] = true
	}
	diff := make([]uint32, 0, len(source))
	for _, id := range source {
		if !known[id] {
			diff = append(diff, id)
		}
	}
	return diff
}

// replaceOrgs 只改当前租户成员的组织关联。
func (e *userEdit) replaceOrgs(ctx context.Context, tx *ent.Tx) error {
	before, after := e.current.OrgUnitIds, e.Data.OrgUnitIds
	if remove := omittedIDs(before, after); len(remove) > 0 {
		_, err := tx.MembershipOrgUnit.Delete().Where(membershiporgunit.TenantID(e.TenantID),
			membershiporgunit.MembershipID(e.member), membershiporgunit.OrgUnitIDIn(remove...)).Exec(ctx)
		if err != nil {
			return err
		}
	}
	// Holo 多组织关联独立于岗位和角色集合。
	adds := []*ent.MembershipOrgUnitCreate{}
	for _, id := range omittedIDs(after, before) {
		adds = append(adds, tx.MembershipOrgUnit.Create().SetTenantID(e.TenantID).SetMembershipID(e.member).SetOrgUnitID(id).
			SetAssignedBy(e.ActorID).SetCreatedBy(e.ActorID).SetStartAt(e.at).SetAssignedAt(e.at).SetStatus(membershiporgunit.StatusActive))
	}
	if len(adds) == 0 {
		return nil
	}
	return tx.MembershipOrgUnit.CreateBulk(adds...).Exec(ctx)
}

// replacePositions 使用 Holo 批量写入方式保持岗位编号和分配人。
func (e *userEdit) replacePositions(ctx context.Context, tx *ent.Tx) error {
	before, after := e.current.PositionIds, e.Data.PositionIds
	if remove := omittedIDs(before, after); len(remove) > 0 {
		_, err := tx.MembershipPosition.Delete().Where(membershipposition.TenantID(e.TenantID),
			membershipposition.MembershipID(e.member), membershipposition.PositionIDIn(remove...)).Exec(ctx)
		if err != nil {
			return err
		}
	}
	// 所有新增岗位已经统一验证所属组织。
	adds := []*ent.MembershipPositionCreate{}
	for _, id := range omittedIDs(after, before) {
		adds = append(adds, tx.MembershipPosition.Create().SetTenantID(e.TenantID).SetMembershipID(e.member).SetPositionID(id).
			SetAssignedBy(e.ActorID).SetCreatedBy(e.ActorID).SetStartAt(e.at).SetAssignedAt(e.at).SetStatus(membershipposition.StatusActive))
	}
	if len(adds) == 0 {
		return nil
	}
	return tx.MembershipPosition.CreateBulk(adds...).Exec(ctx)
}

// replaceRoles 隔离目录只允许操作通用企业角色，既有人员业务授权不参与。
func (e *userEdit) replaceRoles(ctx context.Context, tx *ent.Tx) error {
	if err := e.verifyBookPresets(ctx, tx); err != nil {
		return err
	}
	before, after := e.current.RoleIds, e.Data.RoleIds
	if remove := omittedIDs(before, after); len(remove) > 0 {
		_, err := tx.MembershipRole.Delete().Where(membershiprole.TenantID(e.TenantID),
			membershiprole.MembershipID(e.member), membershiprole.RoleIDIn(remove...)).Exec(ctx)
		if err != nil {
			return err
		}
	}
	return e.addRoles(ctx, tx, omittedIDs(after, before))
}

// addRoles 对明确新增的通用角色，先复用被停用的唯一关联，再批量新增其余关系。
func (e *userEdit) addRoles(ctx context.Context, tx *ent.Tx, ids []uint32) error {
	if e.BookID > 0 && len(ids) > 0 {
		renewed, err := e.reassign(ctx, tx, ids)
		if err != nil {
			return err
		}
		ids = omittedIDs(ids, renewed)
	}
	// 每个关联均包含成员、企业、操作者及生效时间。
	adds := []*ent.MembershipRoleCreate{}
	for _, id := range ids {
		adds = append(adds, tx.MembershipRole.Create().SetTenantID(e.TenantID).SetMembershipID(e.member).SetRoleID(id).
			SetAssignedBy(e.ActorID).SetCreatedBy(e.ActorID).SetStartAt(e.at).SetAssignedAt(e.at).SetStatus(membershiprole.StatusActive))
	}
	if len(adds) == 0 {
		return nil
	}
	return tx.MembershipRole.CreateBulk(adds...).Exec(ctx)
}

// reassign 仅在用户显式勾选、已核准转授并且没有账套分配历史时重新授予通用角色。
func (e *userEdit) reassign(ctx context.Context, tx *ent.Tx, ids []uint32) ([]uint32, error) {
	// 保留有期限或未生效的安排，不按无期限岗位关系提前激活。
	rows, err := tx.MembershipRole.Query().Where(membershiprole.TenantID(e.TenantID), membershiprole.MembershipID(e.member),
		membershiprole.RoleIDIn(ids...), membershiprole.StatusEQ(membershiprole.StatusDisabled), membershiprole.DeletedAtIsNil(),
		membershiprole.EndAtIsNil(), membershiprole.Or(membershiprole.StartAtIsNil(), membershiprole.StartAtLTE(e.at))).
		Select(membershiprole.FieldRoleID).All(ctx)
	if err != nil || len(rows) == 0 {
		return nil, err
	}
	// 不恢复旧分配时间和办理人，本次重新授予从当前时刻开始。
	selected := make([]uint32, 0, len(rows))
	for _, row := range rows {
		selected = append(selected, *row.RoleID)
	}
	return selected, e.renewRoles(ctx, tx, selected)
}

// renewRoles 只更新核实过的本成员关联，若与预期数量不符则整体回滚。
func (e *userEdit) renewRoles(ctx context.Context, tx *ent.Tx, ids []uint32) error {
	n, err := tx.MembershipRole.Update().Where(membershiprole.TenantID(e.TenantID), membershiprole.MembershipID(e.member),
		membershiprole.RoleIDIn(ids...), membershiprole.StatusEQ(membershiprole.StatusDisabled), membershiprole.DeletedAtIsNil()).
		SetAssignedBy(e.ActorID).SetUpdatedBy(e.ActorID).SetStartAt(e.at).SetAssignedAt(e.at).SetStatus(membershiprole.StatusActive).Save(ctx)
	if err != nil {
		return err
	}
	if n != len(ids) {
		return ErrConflict
	}
	return nil
}
