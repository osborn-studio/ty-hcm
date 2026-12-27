// 混件接办人必须是当前有效且持有人事办理权限的负责人，缺资格时不派单并报警。
package data

import (
	"context"
	"time"

	"go-wind-admin/app/admin/service/internal/assignmenttime"
	"go-wind-admin/app/admin/service/internal/data/ent"
	ga "go-wind-admin/app/admin/service/internal/data/ent/hcmassignment"
	dg "go-wind-admin/app/admin/service/internal/data/ent/hcmdirectgrant"
	gr "go-wind-admin/app/admin/service/internal/data/ent/hcmgrant"
	ms "go-wind-admin/app/admin/service/internal/data/ent/hcmmemberscope"
	pb "go-wind-admin/app/admin/service/internal/data/ent/hcmpersonbinding"
	"go-wind-admin/app/admin/service/internal/data/ent/membership"
	mr "go-wind-admin/app/admin/service/internal/data/ent/membershiprole"
	usr "go-wind-admin/app/admin/service/internal/data/ent/user"
)

// mixedLeaderAllowed 只接受当前有效成员、真实绑定且有有效人事办理授权的负责人。
func mixedLeaderAllowed(ctx context.Context, tx *ent.Tx, source MixedSource) error {
	at := source.At
	if at.IsZero() {
		at = time.Now().UTC()
	}
	member, binding, err := mixedLeaderIdentity(ctx, tx, source, at)
	if err != nil {
		return err
	}
	ok, err := mixedDirectAllowed(ctx, tx, source, member, binding, at)
	if err != nil || ok {
		return err
	}
	ok, err = mixedRoleAllowed(ctx, tx, source, member, binding, at)
	if err != nil || ok {
		return err
	}
	return errSecret
}

// mixedLeaderIdentity 当前账号、唯一有效成员和唯一有效人员绑定都必须可核。
func mixedLeaderIdentity(ctx context.Context, tx *ent.Tx, source MixedSource, at time.Time) (*ent.Membership, *ent.HcmPersonBinding, error) {
	ok, err := tx.User.Query().Where(usr.ID(source.Leader), usr.TenantID(uint32(source.Tenant)), usr.StatusEQ(usr.StatusNormal),
		usr.DeletedAtIsNil(), usr.Or(usr.LockedUntilIsNil(), usr.LockedUntilLTE(at))).Exist(ctx)
	if err != nil || !ok {
		return nil, nil, errSecret
	}
	member, err := tx.Membership.Query().Where(membership.TenantID(uint32(source.Tenant)), membership.UserID(source.Leader),
		membership.StatusEQ(membership.StatusActive), membership.DeletedAtIsNil(),
		membership.Or(membership.StartAtIsNil(), membership.StartAtLTE(at)), membership.Or(membership.EndAtIsNil(), membership.EndAtGT(at))).Only(ctx)
	if err != nil || member.ID == 0 {
		return nil, nil, errSecret
	}
	bindings, err := tx.HcmPersonBinding.Query().Where(pb.UserID(int64(source.Leader)), pb.BoundAtLTE(at), pb.EndedAtIsNil()).Limit(2).All(ctx)
	if err != nil || len(bindings) != 1 || bindings[0].PersonKey == "" {
		return nil, nil, errSecret
	}
	return member, bindings[0], nil
}

// mixedDirectAllowed 指授必须有效、允许、已启用菜单且覆盖当前业务日。
func mixedDirectAllowed(ctx context.Context, tx *ent.Tx, source MixedSource, member *ent.Membership, binding *ent.HcmPersonBinding, at time.Time) (bool, error) {
	return tx.HcmDirectGrant.Query().Where(dg.TenantID(source.Tenant), dg.BookID(source.Book), dg.UserID(int64(source.Leader)),
		dg.MembershipID(int64(member.ID)), dg.BindingID(binding.ID), dg.Effect("ALLOW"), dg.MenuEnabled(true), dg.ResourceCode("personnel"),
		dg.ValidFromLTE(at), dg.ValidUntilGT(at), dg.Or(dg.RevokedAtIsNil(), dg.RevokedAtGT(at)), dg.DateFromLTE(at), dg.DateToGTE(at)).Exist(ctx)
}

// mixedRoleAllowed 角色授权必须同时有当前成员角色、有效分配、有效授权和成员范围。
func mixedRoleAllowed(ctx context.Context, tx *ent.Tx, source MixedSource, member *ent.Membership, binding *ent.HcmPersonBinding, at time.Time) (bool, error) {
	roleIDs, err := mixedMemberRoles(ctx, tx, source, member.ID, at)
	if err != nil || len(roleIDs) == 0 {
		return false, err
	}
	assignmentIDs, err := mixedAssignments(ctx, tx, source, member, binding, roleIDs, at)
	if err != nil || len(assignmentIDs) == 0 {
		return false, err
	}
	grants, err := tx.HcmGrant.Query().Where(gr.TenantID(source.Tenant), gr.BookID(source.Book), gr.RoleIDIn(roleIDs...), gr.Effect("ALLOW"),
		gr.MenuEnabled(true), gr.ResourceCode("personnel"), gr.ValidFromLTE(at), gr.ValidUntilGT(at),
		gr.Or(gr.RevokedAtIsNil(), gr.RevokedAtGT(at))).Select(gr.FieldID, gr.FieldRoleID).All(ctx)
	if err != nil {
		return false, err
	}
	return mixedScopeAllowed(ctx, tx, source, grants, assignmentIDs, at)
}

// mixedMemberRoles 只取当前生效成员角色。
func mixedMemberRoles(ctx context.Context, tx *ent.Tx, source MixedSource, membershipID uint32, at time.Time) ([]int64, error) {
	rows, err := tx.MembershipRole.Query().Where(mr.TenantID(uint32(source.Tenant)), mr.MembershipID(membershipID),
		mr.RoleIDGT(0), assignmenttime.Current(at, source.Book)).Select(mr.FieldRoleID).All(ctx)
	if err != nil {
		return nil, err
	}
	ids := make([]int64, 0, len(rows))
	for _, row := range rows {
		if row.RoleID != nil {
			ids = append(ids, int64(*row.RoleID))
		}
	}
	return ids, nil
}

// mixedAssignments 只接受当前分配、真实绑定和账套内的角色。
func mixedAssignments(ctx context.Context, tx *ent.Tx, source MixedSource, member *ent.Membership, binding *ent.HcmPersonBinding, roleIDs []int64, at time.Time) ([]int64, error) {
	rows, err := tx.HcmAssignment.Query().Where(ga.TenantID(source.Tenant), ga.BookID(source.Book), ga.MembershipID(int64(member.ID)),
		ga.BindingID(binding.ID), ga.RoleIDIn(roleIDs...), ga.ValidFromLTE(at), ga.ValidUntilGT(at),
		ga.Or(ga.RevokedAtIsNil(), ga.RevokedAtGT(at))).Select(ga.FieldID, ga.FieldRoleID).All(ctx)
	if err != nil {
		return nil, err
	}
	ids := make([]int64, 0, len(rows))
	for _, row := range rows {
		ids = append(ids, row.ID)
	}
	return ids, nil
}

// mixedScopeAllowed 角色授权仍须有同角色分配的成员范围，不能只凭授权表。
func mixedScopeAllowed(ctx context.Context, tx *ent.Tx, source MixedSource, grants []*ent.HcmGrant, assignmentIDs []int64, at time.Time) (bool, error) {
	for _, grant := range grants {
		ok, err := tx.HcmMemberScope.Query().Where(ms.TenantID(source.Tenant), ms.BookID(source.Book), ms.GrantID(grant.ID),
			ms.RoleID(grant.RoleID), ms.AssignmentIDIn(assignmentIDs...), ms.ValidFromLTE(at), ms.ValidUntilGT(at),
			ms.Or(ms.RevokedAtIsNil(), ms.RevokedAtGT(at)), ms.DateFromLTE(at), ms.DateToGTE(at)).Exist(ctx)
		if err != nil || ok {
			return ok, err
		}
	}
	return false, nil
}
