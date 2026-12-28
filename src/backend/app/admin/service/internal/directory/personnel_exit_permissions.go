// 离职按原件核查角色、个人直授和委托。明确拒绝不随允许一同清除。
package directory

import (
	"go-wind-admin/app/admin/service/internal/adminscope"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmassignment"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmdelegation"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmdirectgrant"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmgrant"
	"go-wind-admin/app/admin/service/internal/roles"
	"time"
)

// checkAccess 每类授权按原始记录批量重验。
func (x *exitSources) checkAccess() error {
	if err := x.checkDirect(); err != nil {
		return err
	}
	if err := x.checkDelegation(); err != nil {
		return err
	}
	return x.checkRoles()
}

// liveGrant 当前和预约都清退，已经到期的历史行不变。
func (x *exitSources) liveGrant(end time.Time, revoked *time.Time) bool {
	return end.After(x.Now) && (revoked == nil || revoked.After(x.Now))
}

// checkDirect 撤销允许不应消除适用拒绝。
func (x *exitSources) checkDirect() error {
	ids := x.revoke["DIRECT_GRANT"]
	if len(ids) == 0 {
		return nil
	}
	rows, err := x.Tx.HcmDirectGrant.Query().Where(hcmdirectgrant.TenantID(x.q.Tenant), hcmdirectgrant.BookID(x.q.Book), hcmdirectgrant.IDIn(ids...)).ForUpdate().All(x.ctx)
	if err != nil {
		return err
	}
	return x.activeDirect(rows, len(ids))
}

// activeDirect 只选择允许。
func (x *exitSources) activeDirect(rows []*ent.HcmDirectGrant, count int) error {
	if len(rows) != count {
		return roles.ErrConflict
	}
	var active []int64
	// 只处理仍有实际或预约效力的允许。
	for _, r := range rows {
		if r.Effect == "DENY" || !x.liveGrant(r.ValidUntil, r.RevokedAt) {
			continue
		}
		if r.Effect != "ALLOW" {
			return roles.ErrConflict
		}
		if !x.shared[grantOrigin{"DIRECT_GRANT", r.ID}] {
			active = append(active, r.ID)
		}
		x.members[uint32(r.MembershipID)] = true
	}
	x.revoke["DIRECT_GRANT"] = active
	return nil
}

// checkDelegation 原委托及受托人的旧会话均须失效。
func (x *exitSources) checkDelegation() error {
	ids := x.revoke["DELEGATION"]
	if len(ids) == 0 {
		return nil
	}
	rows, err := x.Tx.HcmDelegation.Query().Where(hcmdelegation.TenantID(x.q.Tenant), hcmdelegation.BookID(x.q.Book), hcmdelegation.IDIn(ids...)).ForUpdate().All(x.ctx)
	if err != nil {
		return err
	}
	return x.activeDelegation(rows, len(ids))
}

// activeDelegation 核对双方身份。
func (x *exitSources) activeDelegation(rows []*ent.HcmDelegation, count int) error {
	if len(rows) != count {
		return roles.ErrConflict
	}
	var active []int64
	// 同一成员可能参加多项委托。
	for _, r := range rows {
		if !x.liveGrant(r.ValidUntil, r.RevokedAt) {
			continue
		}
		if !x.shared[grantOrigin{"DELEGATION", r.ID}] {
			active = append(active, r.ID)
		}
		x.members[uint32(r.PrincipalMemberID)] = true
		x.members[uint32(r.DelegateMemberID)] = true
	}
	x.revoke["DELEGATION"] = active
	return nil
}

// checkRoles 检查原账套中的精确分配，不能按人员结束所有角色。
func (x *exitSources) checkRoles() error {
	ids := x.revoke["ASSIGNMENT"]
	if len(ids) == 0 {
		return nil
	}
	rows, err := x.Tx.HcmAssignment.Query().Where(hcmassignment.TenantID(x.q.Tenant), hcmassignment.BookID(x.q.Book), hcmassignment.IDIn(ids...)).ForUpdate().All(x.ctx)
	if err != nil {
		return err
	}
	return x.activeRoles(rows, len(ids))
}

// activeRoles 按授权原件判定。
func (x *exitSources) activeRoles(rows []*ent.HcmAssignment, count int) error {
	if len(rows) != count {
		return roles.ErrConflict
	}
	var active, roleIDs []int64
	// 混有拒绝的角色须先独立处理，避免因离职扩大权限。
	for _, r := range rows {
		if !x.liveGrant(r.ValidUntil, r.RevokedAt) {
			continue
		}
		if !x.shared[grantOrigin{"ASSIGNMENT", r.ID}] {
			active, roleIDs = append(active, r.ID), append(roleIDs, r.RoleID)
		}
		x.members[uint32(r.MembershipID)] = true
	}
	x.revoke["ASSIGNMENT"] = active
	return x.covered(roleIDs)
}

// covered 保留所有有效拒绝和管理时段，接替人不能只覆盖当前时刻。
func (x *exitSources) covered(ids []int64) error {
	if len(ids) == 0 {
		return nil
	}
	deny, err := x.Tx.HcmGrant.Query().Where(hcmgrant.TenantID(x.q.Tenant), hcmgrant.BookID(x.q.Book), hcmgrant.RoleIDIn(ids...),
		hcmgrant.Effect("DENY"), hcmgrant.ValidUntilGT(x.Now), hcmgrant.Or(hcmgrant.RevokedAtIsNil(), hcmgrant.RevokedAtGT(x.Now))).Exist(x.ctx)
	if err != nil {
		return err
	}
	if deny {
		return roles.ErrConflict
	}
	// 核对每一段真实覆盖。
	r := adminscope.Removal{Tenant: x.Actor.TenantID, Book: x.q.Book, At: x.Now, IDs: x.revoke["ASSIGNMENT"]}
	ok, err := r.Covered(x.ctx, x.Tx.Client())
	if err == nil && !ok {
		return roles.ErrConflict
	}
	return err
}
