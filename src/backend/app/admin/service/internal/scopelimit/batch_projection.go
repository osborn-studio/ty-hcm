// 企业级投影按涉及的权限整体刷新，其他账套的有效和预约允许仍须计入。
package scopelimit

import (
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmgrant"
	"go-wind-admin/app/admin/service/internal/data/ent/rolepermission"
	"go-wind-admin/app/admin/service/internal/roles"
)

// projections 平台角色与权限的唯一关联。
type projections struct {
	desired map[uint32]bool // 全部账套共同决定的状态
	on      []uint32        // 待开启的关联主键
	off     []uint32        // 待关闭的关联主键
}

// project 批量读取本角色受影响的所有权限目录。
func (b *batch) project() error {
	in := b.first
	all, err := b.tx.HcmGrant.Query().Where(hcmgrant.TenantID(in.TenantID), hcmgrant.RoleID(in.RoleID),
		hcmgrant.PermissionIDIn(b.permissions...), hcmgrant.Effect("ALLOW"), hcmgrant.MenuEnabled(true),
		hcmgrant.ValidUntilGT(in.At), hcmgrant.Or(hcmgrant.RevokedAtIsNil(), hcmgrant.RevokedAtGT(in.At))).
		Select(hcmgrant.FieldPermissionID).All(b.ctx)
	if err != nil {
		return err
	}
	// 只关闭本次涉及且在所有账套均已失效的权限。
	p := projections{desired: map[uint32]bool{}}
	var ids []uint32
	for _, id := range b.permissions {
		p.desired[uint32(id)] = false
		ids = append(ids, uint32(id))
	}
	for _, g := range all {
		p.desired[uint32(g.PermissionID)] = true
	}
	return b.projectExisting(ids, &p)
}

// projectExisting 不覆盖平台拒绝、软删除或重复的权限关系。
func (b *batch) projectExisting(ids []uint32, p *projections) error {
	rows, err := b.tx.RolePermission.Query().Where(rolepermission.TenantID(uint32(b.first.TenantID)),
		rolepermission.RoleID(uint32(b.first.RoleID)), rolepermission.PermissionIDIn(ids...)).All(b.ctx)
	if err != nil {
		return err
	}
	for _, r := range rows {
		if err = p.existing(r); err != nil {
			return err
		}
	}
	// 启停分别使用同一条更新语句。
	if err = b.setStatus(p.on, rolepermission.StatusOn); err != nil {
		return err
	}
	if err = b.setStatus(p.off, rolepermission.StatusOff); err != nil {
		return err
	}
	return b.createLinks(p.desired)
}

// existing 只纳入真正需要修改的关联。
func (p *projections) existing(r *ent.RolePermission) error {
	if r.PermissionID == nil || r.DeletedAt != nil || r.Effect == nil || *r.Effect != rolepermission.EffectAllow {
		return roles.ErrConflict
	}
	wanted, ok := p.desired[*r.PermissionID]
	if !ok {
		return roles.ErrConflict
	}
	delete(p.desired, *r.PermissionID)
	// 已有关系只调整启用状态。
	if wanted && (r.Status == nil || *r.Status != rolepermission.StatusOn) {
		p.on = append(p.on, r.ID)
	} else if !wanted && (r.Status == nil || *r.Status != rolepermission.StatusOff) {
		p.off = append(p.off, r.ID)
	}
	return nil
}

// setStatus 更新本角色的既有关系。
func (b *batch) setStatus(ids []uint32, state rolepermission.Status) error {
	if len(ids) == 0 {
		return nil
	}
	return b.tx.RolePermission.Update().Where(rolepermission.TenantID(uint32(b.first.TenantID)),
		rolepermission.RoleID(uint32(b.first.RoleID)), rolepermission.IDIn(ids...)).SetStatus(state).Exec(b.ctx)
}

// createLinks 空上限不新增关联。
func (b *batch) createLinks(wanted map[uint32]bool) error {
	var rows []*ent.RolePermissionCreate
	for id, enabled := range wanted {
		if enabled {
			rows = append(rows, b.tx.RolePermission.Create().SetTenantID(uint32(b.first.TenantID)).SetRoleID(uint32(b.first.RoleID)).
				SetPermissionID(id).SetEffect(rolepermission.EffectAllow).SetStatus(rolepermission.StatusOn))
		}
	}
	if len(rows) == 0 {
		return nil
	}
	return b.tx.RolePermission.CreateBulk(rows...).Exec(b.ctx)
}
