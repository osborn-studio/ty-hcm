// Holo RolePermissionRepo 权限替换限于通用目录，使用批量写入。
package directory

import (
	"context"
	"slices"

	api "go-wind-admin/api/gen/go/identity/service/v1"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/rolepermission"
)

// directorySet 关联编号必须为非零且不能重复。
func directorySet(ids []uint32) (map[uint32]bool, error) {
	seen := map[uint32]bool{}
	for _, id := range ids {
		if id == 0 || seen[id] {
			return nil, ErrInvalid
		}
		seen[id] = true
	}
	return seen, nil
}

// checkPermissionGrant 校验目录内可授范围与父级菜单。
func checkPermissionGrant(items []*api.DirectoryItem, op *Operation) error {
	ids, err := directorySet(op.Data.PermissionIds)
	if err != nil {
		return err
	}
	return validGrantSet(items, op, ids)
}

// validGrantSet 编号必须属于目录，维护必须同时带查看权限。
func validGrantSet(items []*api.DirectoryItem, op *Operation, ids map[uint32]bool) error {
	matched := 0
	for _, item := range items {
		if !ids[item.Id] {
			continue
		}
		if !op.Admin && !slices.Contains(op.Codes, item.Code) {
			return ErrForbidden
		}
		if item.ParentId != 0 && !ids[item.ParentId] {
			return ErrInvalid
		}
		matched++
	}
	// 拒绝未知编号，以免误认为已经授予。
	if matched != len(ids) {
		return ErrInvalid
	}
	return nil
}

// checkDelegableRoles 维护或转授角色时，原角色各项授权也须在操作人权限以内。
func checkDelegableRoles(ctx context.Context, db *ent.Client, op *Operation, ids []uint32) error {
	if len(ids) == 0 {
		return nil
	}
	catalog, err := permissionCatalog(ctx, db)
	if err != nil {
		return err
	}
	links, err := permissionLinks(ctx, db, op.TenantID, ids)
	if err != nil {
		return err
	}
	return op.checkRoleLinks(ctx, db, catalog, links)
}

// checkOldPermissions 排除目录外权限、隐式拒绝及管理员专用权限。
func checkOldPermissions(op *Operation, catalog []*api.DirectoryItem, links []*ent.RolePermission) error {
	allowed := map[uint32]bool{}
	for _, item := range catalog {
		allowed[item.Id] = op.Admin || slices.Contains(op.Codes, item.Code)
	}
	for _, link := range links {
		if !allowed[*link.PermissionID] || orgValue(link.Effect) != rolepermission.EffectAllow {
			return ErrForbidden
		}
	}
	return nil
}

// replacePermissions 清理本次目录内的旧选择，空集合表示全部取消。
func replacePermissions(ctx context.Context, tx *ent.Tx, op *Operation, id uint32) error {
	items, err := permissionCatalog(ctx, tx.Client())
	if err != nil {
		return err
	}
	if err = checkPermissionGrant(items, op); err != nil {
		return err
	}
	ids := make([]uint32, 0, len(items))
	for _, item := range items {
		ids = append(ids, item.Id)
	}
	// 只替换当前企业、当前角色、当前可用目录内的允许关系。
	_, err = tx.RolePermission.Delete().Where(rolepermission.TenantID(op.TenantID), rolepermission.RoleID(id),
		rolepermission.PermissionIDIn(ids...), rolepermission.EffectEQ(rolepermission.EffectAllow)).Exec(ctx)
	if err != nil || len(op.Data.PermissionIds) == 0 {
		return err
	}
	return assignPermissions(ctx, tx, op, id)
}

// assignPermissions 复用 Holo 关联字段和库级唯一约束，一次写入所有授权。
func assignPermissions(ctx context.Context, tx *ent.Tx, op *Operation, id uint32) error {
	links := make([]*ent.RolePermissionCreate, 0, len(op.Data.PermissionIds))
	for _, pid := range op.Data.PermissionIds {
		links = append(links, tx.RolePermission.Create().SetTenantID(op.TenantID).SetRoleID(id).SetPermissionID(pid).
			SetCreatedBy(op.ActorID).SetStatus(rolepermission.StatusOn).SetEffect(rolepermission.EffectAllow))
	}
	return tx.RolePermission.CreateBulk(links...).Exec(ctx)
}
