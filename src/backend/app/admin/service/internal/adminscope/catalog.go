// 目录核验：授权引用的权限与菜单必须是真实、有效且唯一的平台目录，并且与菜单、本企业当前角色之间保持真实有效的关联。
package adminscope

import (
	"context"

	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/menu"
	"go-wind-admin/app/admin/service/internal/data/ent/permission"
	"go-wind-admin/app/admin/service/internal/data/ent/permissionmenu"
	"go-wind-admin/app/admin/service/internal/data/ent/rolepermission"
)

// loadCatalog 按稳定编码、名称和路径定位管理域引用的平台目录；目录缺失或不唯一时没有可用引用。
func (r *reader) loadCatalog(ctx context.Context) (bool, error) {
	p := r.db.Permission.Query().Where(permission.CodeEQ(permissionCode), permission.DeletedAtIsNil(),
		permission.StatusEQ(permission.StatusOn)).Limit(2)
	var err error
	// 权限目录全局唯一，仍按不唯一处理以防万一。
	if r.permission, err = single(ctx, p.All, permissionID); err != nil {
		return true, err
	}
	m := r.db.Menu.Query().Where(menu.NameEQ(menuName), menu.PathEQ(menuPath), menu.DeletedAtIsNil(),
		menu.StatusEQ(menu.StatusOn)).Limit(2)
	// 同名同路径的菜单不唯一时不得选取首条。
	if r.menu, err = single(ctx, m.All, menuID); err != nil {
		return true, err
	}
	// 任一目录缺失或不唯一都不能作为授权引用。
	return r.permission == 0 || r.menu == 0, nil
}

// loadRelations 核对目录项之间的真实平台连接：ON 的权限与 ON 的菜单之间须有未删除的权限菜单关联，
// 本企业的当前角色与该权限之间须有未删除、状态 ON、效果 ALLOW 的角色权限关联。只按角色标识核对，不按名称或编码放权。
func (r *reader) loadRelations(ctx context.Context) (bool, error) {
	linked, err := r.menuLinked(ctx)
	// 关联读取失败不得当作没有关联。
	if err != nil {
		return true, err
	}
	// 权限与菜单未连接时没有可用的平台连接，不再核对角色。
	if !linked {
		return true, nil
	}
	linked, err = r.roleLinked(ctx)
	// 关联读取失败不得当作没有关联。
	if err != nil {
		return true, err
	}
	// 目录项存在但与本企业当前角色的关联已失效时，不保留任何管理能力。
	return !linked, nil
}

// menuLinked 判断 ON 的权限与 ON 的菜单之间是否存在未删除的权限菜单关联。
func (r *reader) menuLinked(ctx context.Context) (bool, error) {
	return r.db.PermissionMenu.Query().Where(permissionmenu.PermissionIDEQ(r.permission),
		permissionmenu.MenuIDEQ(r.menu), permissionmenu.DeletedAtIsNil()).Exist(ctx)
}

// roleLinked 判断本企业的当前角色对该权限是否存在未删除、状态 ON、效果 ALLOW 的角色权限关联。
func (r *reader) roleLinked(ctx context.Context) (bool, error) {
	return r.db.RolePermission.Query().Where(rolepermission.TenantIDEQ(r.subject.TenantID),
		rolepermission.RoleIDEQ(r.subject.RoleID), rolepermission.PermissionIDEQ(r.permission),
		rolepermission.DeletedAtIsNil(), rolepermission.StatusEQ(rolepermission.StatusOn),
		rolepermission.EffectEQ(rolepermission.EffectAllow)).Exist(ctx)
}

// single 读取至多一条目录记录并返回其标识；没有或不唯一时返回零。
func single[T any](ctx context.Context, all func(context.Context) ([]T, error), id func(T) uint32) (uint32, error) {
	items, err := all(ctx)
	// 目录读取失败不得当作没有目录。
	if err != nil {
		return 0, err
	}
	// 目录缺失或不唯一时无法确认引用。
	if len(items) != 1 {
		return 0, nil
	}
	return id(items[0]), nil
}

// permissionID 返回权限目录标识。
func permissionID(p *ent.Permission) uint32 { return p.ID }

// menuID 返回菜单目录标识。
func menuID(m *ent.Menu) uint32 { return m.ID }
