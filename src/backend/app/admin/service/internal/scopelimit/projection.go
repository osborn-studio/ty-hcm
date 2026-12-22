// 业务角色与平台权限的企业级关联只用于粗粒度筛选。
package scopelimit

import (
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmgrant"
	"go-wind-admin/app/admin/service/internal/data/ent/rolepermission"
	"go-wind-admin/app/admin/service/internal/roles"
)

// project 若核准目录更换权限标识，同步处理旧权限的投影。
func (s *revision) project() error {
	if s.previous != nil && s.previous.PermissionID != s.PermissionID {
		if err := s.syncPermission(s.previous.PermissionID); err != nil {
			return err
		}
	}
	return s.syncPermission(s.PermissionID)
}

// syncPermission 其他账套、事项仍有当前或预约授权时不得撤下共有关系。
func (s *revision) syncPermission(id int64) error {
	anyGrant, err := s.tx.HcmGrant.Query().Where(hcmgrant.TenantID(s.TenantID), hcmgrant.RoleID(s.RoleID),
		hcmgrant.PermissionID(id), hcmgrant.Effect("ALLOW"), hcmgrant.MenuEnabled(true),
		hcmgrant.ValidUntilGT(s.At), hcmgrant.Or(hcmgrant.RevokedAtIsNil(), hcmgrant.RevokedAtGT(s.At))).Exist(s.ctx)
	if err != nil {
		return err
	}
	// 退出最后一份允许只关闭投影，不新增拒绝。
	state := rolepermission.StatusOff
	if anyGrant {
		state = rolepermission.StatusOn
	}
	return s.persist(uint32(id), state)
}

// persist 每个企业的角色、权限组合只保留一个关联。
func (s *revision) persist(id uint32, state rolepermission.Status) error {
	tid, rid := uint32(s.TenantID), uint32(s.RoleID)
	p, err := s.tx.RolePermission.Query().Where(rolepermission.TenantID(tid), rolepermission.RoleID(rid),
		rolepermission.PermissionID(id)).Only(s.ctx)
	// 首次建立允许关系。
	if ent.IsNotFound(err) {
		return s.addPermission(id, state)
	}
	if err != nil {
		return err
	}
	// 不复活软删除和显式拒绝的关联。
	if p.DeletedAt != nil || p.Effect == nil || *p.Effect != rolepermission.EffectAllow {
		return roles.ErrConflict
	}
	// 已经符合预期的投影无需改写。
	if p.Status != nil && *p.Status == state {
		return nil
	}
	return s.tx.RolePermission.UpdateOne(p).SetStatus(state).Exec(s.ctx)
}

// addPermission 首次配置空上限不产生平台权限关联。
func (s *revision) addPermission(id uint32, state rolepermission.Status) error {
	if state == rolepermission.StatusOff {
		return nil
	}
	return s.tx.RolePermission.Create().SetTenantID(uint32(s.TenantID)).SetRoleID(uint32(s.RoleID)).SetPermissionID(id).
		SetEffect(rolepermission.EffectAllow).SetStatus(state).Exec(s.ctx)
}
