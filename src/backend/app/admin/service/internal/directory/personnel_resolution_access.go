// 变动前检查同一企业所有相关账套与当前、未来管理员覆盖。
package directory

import (
	"go-wind-admin/app/admin/service/internal/adminscope"
	"go-wind-admin/app/admin/service/internal/continuity"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmassignment"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmdelegation"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmdirectgrant"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmgrant"
	"go-wind-admin/app/admin/service/internal/roles"
	"go-wind-admin/pkg/entgo/viewer"
)

// permissions 本人适用的直接拒绝不得借解绑消除。
func (c *identityChange) permissions(users, members []int64) error {
	grants, err := c.Tx.HcmDirectGrant.Query().Where(hcmdirectgrant.UserIDIn(users...), hcmdirectgrant.ValidUntilGT(c.Now),
		hcmdirectgrant.Or(hcmdirectgrant.RevokedAtIsNil(), hcmdirectgrant.RevokedAtGT(c.Now))).
		Order(ent.Asc(hcmdirectgrant.FieldID)).ForShare().All(viewer.NewSystemViewerContext(c.ctx))
	if err != nil {
		return err
	}
	// 拒绝比授权优先，不能转给另一人。
	for _, g := range grants {
		if g.TenantID != c.q.Tenant || g.Effect != "ALLOW" {
			return roles.ErrConflict
		}
	}
	c.digest = orgDigest(c.digest, grants)
	return c.delegationsForMembers(members)
}

// delegationsForMembers 委托双方和未来预约都要重新核对。
func (c *identityChange) delegationsForMembers(members []int64) error {
	links, err := c.Tx.HcmDelegation.Query().Where(hcmdelegation.TenantID(c.q.Tenant), hcmdelegation.ValidUntilGT(c.Now),
		hcmdelegation.Or(hcmdelegation.PrincipalMemberIDIn(members...), hcmdelegation.DelegateMemberIDIn(members...))).
		Order(ent.Asc(hcmdelegation.FieldID)).ForShare().All(c.ctx)
	if err != nil {
		return err
	}
	c.digest = orgDigest(c.digest, links)
	return c.checkAssignments(members)
}

// checkAssignments 保守核验涉及的当前和预约角色拒绝。
func (c *identityChange) checkAssignments(members []int64) error {
	rows, err := c.Tx.HcmAssignment.Query().Where(hcmassignment.TenantID(c.q.Tenant), hcmassignment.MembershipIDIn(members...),
		hcmassignment.ValidUntilGT(c.Now), hcmassignment.Or(hcmassignment.RevokedAtIsNil(), hcmassignment.RevokedAtGT(c.Now))).
		Order(ent.Asc(hcmassignment.FieldID)).ForShare().All(c.ctx)
	if err != nil {
		return err
	}
	// 批量核对所涉角色。
	var ids []int64
	for _, a := range rows {
		ids = append(ids, a.RoleID)
	}
	c.digest = orgDigest(c.digest, rows)
	if len(ids) == 0 {
		return nil
	}
	return c.denyCheck(ids)
}

// denyCheck 有拒绝约束时保持原状，由管理人另行核实。
func (c *identityChange) denyCheck(ids []int64) error {
	denied, err := c.Tx.HcmGrant.Query().Where(hcmgrant.TenantID(c.q.Tenant), hcmgrant.RoleIDIn(ids...), hcmgrant.Effect("DENY"),
		hcmgrant.ValidUntilGT(c.Now), hcmgrant.Or(hcmgrant.RevokedAtIsNil(), hcmgrant.RevokedAtGT(c.Now))).Exist(c.ctx)
	if err != nil {
		return err
	}
	if denied {
		return roles.ErrConflict
	}
	return nil
}

// continuity 将全部待清退账号一次性排除，不能让其互相充当接替人。
func (c *identityChange) continuity() error {
	before, err := adminscope.Timeline(c.ctx, c.Tx.Client(), c.Actor.TenantID, c.Now)
	if err != nil {
		return err
	}
	remove := map[uint32]bool{}
	for _, in := range c.withdraw {
		remove[in.UserID] = true
	}
	return c.checkCoverage(before, remove)
}

// checkCoverage 核对受影响的全部账套。
func (c *identityChange) checkCoverage(before []continuity.Window, remove map[uint32]bool) error {
	var after []continuity.Window
	scopes := map[string]bool{}
	for _, w := range before {
		if remove[w.UserID] {
			scopes[w.Scope] = true
		} else {
			after = append(after, w)
		}
	}
	// 覆盖范围必须连续，含未来已批准的生效边界。
	for key := range scopes {
		if !continuity.CanChange(continuity.Scope{TenantID: c.Actor.TenantID, Key: key}, c.Now, before, after) {
			return roles.ErrConflict
		}
	}
	return nil
}
