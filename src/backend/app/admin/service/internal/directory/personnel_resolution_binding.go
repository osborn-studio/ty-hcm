// 核对全局人员绑定，只允许清退同一企业内可完整核实的账号。
package directory

import (
	"fmt"
	"go-wind-admin/app/admin/service/internal/accountwrite"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmaccountepoch"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmpersonbinding"
	"go-wind-admin/app/admin/service/internal/data/ent/membership"
	"go-wind-admin/app/admin/service/internal/roles"
	"go-wind-admin/pkg/entgo/viewer"
)

// bindingReview 原记录逐项保留，拆分不复活上次已经结束的绑定。
func (c *identityChange) bindingReview() error {
	rows, err := c.Tx.HcmPersonBinding.Query().Where(hcmpersonbinding.PersonKey(c.subject.PersonKey)).
		Order(ent.Asc(hcmpersonbinding.FieldID)).ForUpdate().All(viewer.NewSystemViewerContext(c.ctx))
	if err != nil {
		return err
	}
	c.digest = orgDigest(c.digest, rows)
	return c.bindingUsers(rows)
}

// bindingUsers 只清退尚未结束的关联。
func (c *identityChange) bindingUsers(rows []*ent.HcmPersonBinding) error {
	var users []uint32
	for _, b := range rows {
		if b.UserID <= 0 || int64(uint32(b.UserID)) != b.UserID {
			return roles.ErrConflict
		}
		c.impact("BINDING", fmt.Sprint(b.ID))
		if b.EndedAt == nil {
			users = append(users, uint32(b.UserID))
		}
	}
	// 锁定绑定版本，不许执行时再顺带清理新绑定。
	if len(users) == 0 {
		return nil
	}
	return c.checkMembers(users)
}

// checkMembers 使用系统视图核清跨企业影响，不向客户端投影成员或账号。
func (c *identityChange) checkMembers(users []uint32) error {
	rows, err := c.Tx.Membership.Query().Where(membership.UserIDIn(users...), membership.DeletedAtIsNil()).
		Order(ent.Asc(membership.FieldID)).ForUpdate().All(viewer.NewSystemViewerContext(c.ctx))
	if err != nil {
		return err
	}
	if len(rows) != len(users) {
		return roles.ErrConflict
	}
	return c.indexMembers(rows)
}

// indexMembers 一个账号在企业内仅能指向一位确定成员。
func (c *identityChange) indexMembers(rows []*ent.Membership) error {
	members := map[int64]uint32{}
	var ids []int64
	for _, m := range rows {
		if m.TenantID == nil || *m.TenantID != c.Actor.TenantID || m.UserID == nil || members[int64(*m.UserID)] != 0 {
			return roles.ErrConflict
		}
		members[int64(*m.UserID)] = m.ID
		ids = append(ids, int64(*m.UserID))
	}
	c.digest = orgDigest(c.digest, members)
	return c.checkEpochs(members, ids)
}

// checkEpochs 每个账号必须有唯一可核准的失效代次。
func (c *identityChange) checkEpochs(members map[int64]uint32, ids []int64) error {
	rows, err := c.Tx.HcmAccountEpoch.Query().Where(hcmaccountepoch.IDIn(ids...)).
		Order(ent.Asc(hcmaccountepoch.FieldID)).ForUpdate().All(viewer.NewSystemViewerContext(c.ctx))
	if err != nil {
		return err
	}
	if len(rows) != len(ids) {
		return roles.ErrConflict
	}
	return c.prepareAccounts(rows, members, ids)
}

// prepareAccounts 逐一记录失效前版本，权限在锁内批量核验。
func (c *identityChange) prepareAccounts(rows []*ent.HcmAccountEpoch, members map[int64]uint32, ids []int64) error {
	var keys []int64
	for _, row := range rows {
		c.withdraw = append(c.withdraw, accountwrite.Input{Action: "UNBIND", UserID: uint32(row.ID), TenantID: c.Actor.TenantID,
			MembershipID: members[row.ID], ExpectedVersion: row.Version, At: c.Now})
		keys = append(keys, int64(members[row.ID]))
	}
	// 仅对核准账户执行，不接受后续扩大。
	c.digest = orgDigest(c.digest, rows)
	if err := c.permissions(ids, keys); err != nil {
		return err
	}
	return c.continuity()
}

// unbind 由平台在当前事务内逐个核验并办理解绑，不跳过绑定校验、预约清退或失效代次。
func (c *identityChange) unbind() error {
	for _, in := range c.withdraw {
		if _, err := accountwrite.Apply(c.ctx, c.Tx, in); err != nil {
			return err
		}
	}
	return nil
}
