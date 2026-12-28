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

// mixedLeaderCheck 固定一次调度的企业与核验时刻，避免逐项查询漂移。
type mixedLeaderCheck struct {
	ctx    context.Context // 当前事务上下文
	tx     *ent.Tx         // 已锁企业管理事务
	source MixedSource     // 原单或原批来源与负责人
	at     time.Time       // 本次调度判定时点
}

// mixedLeaderAllowed 只接受当前有效成员、真实绑定且有有效人事办理授权的负责人。
func mixedLeaderAllowed(ctx context.Context, tx *ent.Tx, source MixedSource) error {
	at := source.At
	if at.IsZero() {
		at = time.Now().UTC()
	}
	check := mixedLeaderCheck{ctx: ctx, tx: tx, source: source, at: at}
	member, binding, err := check.identity()
	if err != nil {
		return err
	}
	// 直授覆盖即可，否则回查当前角色授权及成员范围。
	ok, err := check.direct(member, binding)
	if err != nil || ok {
		return err
	}
	ok, err = check.roleAllowed(member, binding)
	if err != nil || ok {
		return err
	}
	return errSecret
}

// identity 当前账号、唯一有效成员和唯一有效人员绑定都必须可核。
func (c mixedLeaderCheck) identity() (*ent.Membership, *ent.HcmPersonBinding, error) {
	active, err := c.tx.User.Query().Where(usr.ID(c.source.Leader), usr.TenantID(uint32(c.source.Tenant)),
		usr.StatusEQ(usr.StatusNormal), usr.DeletedAtIsNil(), usr.Or(usr.LockedUntilIsNil(), usr.LockedUntilLTE(c.at))).Exist(c.ctx)
	if err != nil || !active {
		return nil, nil, errSecret
	}
	// 同一账号在有效期内只允许一条成员记录。
	member, err := c.tx.Membership.Query().Where(membership.TenantID(uint32(c.source.Tenant)), membership.UserID(c.source.Leader),
		membership.StatusEQ(membership.StatusActive), membership.DeletedAtIsNil(),
		membership.Or(membership.StartAtIsNil(), membership.StartAtLTE(c.at)), membership.Or(membership.EndAtIsNil(), membership.EndAtGT(c.at))).Only(c.ctx)
	if err != nil || member.ID == 0 {
		return nil, nil, errSecret
	}
	// 当前绑定必须唯一且带稳定自然人标识。
	bindings, err := c.tx.HcmPersonBinding.Query().Where(pb.UserID(int64(c.source.Leader)), pb.BoundAtLTE(c.at), pb.EndedAtIsNil()).Limit(2).All(c.ctx)
	if err != nil || len(bindings) != 1 || bindings[0].PersonKey == "" {
		return nil, nil, errSecret
	}
	return member, bindings[0], nil
}

// direct 直授必须有效、允许、已启用菜单且覆盖当前业务日。
func (c mixedLeaderCheck) direct(member *ent.Membership, binding *ent.HcmPersonBinding) (bool, error) {
	return c.tx.HcmDirectGrant.Query().Where(dg.TenantID(c.source.Tenant), dg.BookID(c.source.Book), dg.UserID(int64(c.source.Leader)),
		dg.MembershipID(int64(member.ID)), dg.BindingID(binding.ID), dg.Effect("ALLOW"), dg.MenuEnabled(true), dg.ResourceCode("personnel"),
		dg.ValidFromLTE(c.at), dg.ValidUntilGT(c.at), dg.Or(dg.RevokedAtIsNil(), dg.RevokedAtGT(c.at)),
		dg.DateFromLTE(c.at), dg.DateToGTE(c.at)).Exist(c.ctx)
}

// roleAllowed 角色授权必须同时有当前成员角色、有效分配、有效授权和成员范围。
func (c mixedLeaderCheck) roleAllowed(member *ent.Membership, binding *ent.HcmPersonBinding) (bool, error) {
	roleIDs, err := c.memberRoles(member.ID)
	if err != nil || len(roleIDs) == 0 {
		return false, err
	}
	assignmentIDs, err := c.assignments(member, binding, roleIDs)
	if err != nil || len(assignmentIDs) == 0 {
		return false, err
	}
	// 授权仍需当前有效且启用人事资源。
	grants, err := c.tx.HcmGrant.Query().Where(gr.TenantID(c.source.Tenant), gr.BookID(c.source.Book), gr.RoleIDIn(roleIDs...),
		gr.Effect("ALLOW"), gr.MenuEnabled(true), gr.ResourceCode("personnel"), gr.ValidFromLTE(c.at), gr.ValidUntilGT(c.at),
		gr.Or(gr.RevokedAtIsNil(), gr.RevokedAtGT(c.at))).Select(gr.FieldID, gr.FieldRoleID).All(c.ctx)
	if err != nil {
		return false, err
	}
	return c.scopeAllowed(grants, assignmentIDs)
}

// memberRoles 只取当前生效成员角色。
func (c mixedLeaderCheck) memberRoles(membershipID uint32) ([]int64, error) {
	rows, err := c.tx.MembershipRole.Query().Where(mr.TenantID(uint32(c.source.Tenant)), mr.MembershipID(membershipID),
		mr.RoleIDGT(0), assignmenttime.Current(c.at, c.source.Book)).Select(mr.FieldRoleID).All(c.ctx)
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

// assignments 只接受当前分配、真实绑定和账套内的角色。
func (c mixedLeaderCheck) assignments(member *ent.Membership, binding *ent.HcmPersonBinding, roleIDs []int64) ([]int64, error) {
	rows, err := c.tx.HcmAssignment.Query().Where(ga.TenantID(c.source.Tenant), ga.BookID(c.source.Book), ga.MembershipID(int64(member.ID)),
		ga.BindingID(binding.ID), ga.RoleIDIn(roleIDs...), ga.ValidFromLTE(c.at), ga.ValidUntilGT(c.at),
		ga.Or(ga.RevokedAtIsNil(), ga.RevokedAtGT(c.at))).Select(ga.FieldID, ga.FieldRoleID).All(c.ctx)
	if err != nil {
		return nil, err
	}
	ids := make([]int64, 0, len(rows))
	for _, row := range rows {
		ids = append(ids, row.ID)
	}
	return ids, nil
}

// scopeAllowed 角色授权仍须有同角色分配的成员范围，不能只凭授权表。
func (c mixedLeaderCheck) scopeAllowed(grants []*ent.HcmGrant, assignmentIDs []int64) (bool, error) {
	for _, grant := range grants {
		ok, err := c.tx.HcmMemberScope.Query().Where(ms.TenantID(c.source.Tenant), ms.BookID(c.source.Book), ms.GrantID(grant.ID),
			ms.RoleID(grant.RoleID), ms.AssignmentIDIn(assignmentIDs...), ms.ValidFromLTE(c.at), ms.ValidUntilGT(c.at),
			ms.Or(ms.RevokedAtIsNil(), ms.RevokedAtGT(c.at)), ms.DateFromLTE(c.at), ms.DateToGTE(c.at)).Exist(c.ctx)
		if err != nil || ok {
			return ok, err
		}
	}
	return false, nil
}
