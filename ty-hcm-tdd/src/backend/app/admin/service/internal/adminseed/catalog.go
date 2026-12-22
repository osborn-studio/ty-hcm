// 管理动作引用的真实平台目录：权限码、Hcm 菜单及其菜单和角色关联。全局目录同标识只建一次。
package adminseed

import (
	"context"

	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/menu"
	"go-wind-admin/app/admin/service/internal/data/ent/permission"
	"go-wind-admin/app/admin/service/internal/data/ent/permissionmenu"
	"go-wind-admin/app/admin/service/internal/data/ent/rolepermission"
)

// 平台目录的固定标识。
const (
	permissionCode = "hcm:platform:manage" // 平台管理权限码
	permissionName = "HCM 平台管理"            // 权限显示名
	menuName       = "Hcm"                 // HCM 模块菜单名
	menuPath       = "/hcm"                // HCM 模块入口路径
)

// catalog 保存管理授权引用的平台目录标识。
type catalog struct {
	permission uint32 // sys_permissions 标识
	menu       uint32 // sys_menus 标识
}

// linkCatalog 核实或建立权限码和 Hcm 菜单，再把权限关联到菜单和本企业的管理员角色。
func (s *seeding) linkCatalog(ctx context.Context) (catalog, error) {
	cat, err := s.ensureCatalog(ctx)
	// 目录标识无效时不建立关联。
	if err != nil {
		return cat, err
	}
	// 菜单关联和角色关联各自幂等，已存在且一致的直接复用。
	if err = s.linkMenu(ctx, cat); err != nil {
		return cat, err
	}
	return cat, s.linkRole(ctx, cat)
}

// ensureCatalog 建立或严格核实后复用启用的平台管理权限码和 HCM 模块菜单。
func (s *seeding) ensureCatalog(ctx context.Context) (catalog, error) {
	p, err := s.platformPermission(ctx)
	// 权限目录不可用时不能建立菜单。
	if err != nil {
		return catalog{}, err
	}
	m, err := s.platformMenu(ctx)
	// 两者都可用才返回标识。
	return catalog{permission: p, menu: m}, err
}

// platformPermission 没有权限码时建立；已存在时须恰好一条、启用且未删除，否则不接管。
func (s *seeding) platformPermission(ctx context.Context) (uint32, error) {
	rows, err := s.tx.Permission.Query().Where(permission.Code(permissionCode)).All(ctx)
	// 无法核实既有目录时不新增。
	if err != nil {
		return 0, err
	}
	// 新库尚无该权限码时建立启用的目录项。
	if len(rows) == 0 {
		p, err := s.tx.Permission.Create().SetName(permissionName).SetCode(permissionCode).SetStatus(permission.StatusOn).Save(ctx)
		return p.ID, err
	}
	// 全局目录内同码只能有一条，且不得停用或删除。
	if len(rows) != 1 || !enabled(rows[0].Status) || rows[0].DeletedAt != nil {
		return 0, ErrConflict
	}
	return rows[0].ID, nil
}

// platformMenu 没有同名或同路径菜单时建立；已有时须恰好一条、名称路径一致、启用且未删除。
func (s *seeding) platformMenu(ctx context.Context) (uint32, error) {
	rows, err := s.tx.Menu.Query().Where(menu.Or(menu.Name(menuName), menu.Path(menuPath))).All(ctx)
	// 无法核实既有目录时不新增。
	if err != nil {
		return 0, err
	}
	// 新库尚无该菜单时在根目录下建立 HCM 模块入口。
	if len(rows) == 0 {
		m, err := s.tx.Menu.Create().SetName(menuName).SetPath(menuPath).SetType(menu.TypeCatalog).
			SetStatus(menu.StatusOn).Save(ctx)
		return m.ID, err
	}
	// 同名或同路径的菜单只能有一条且完全匹配，不按名称或路径单独接管。
	if len(rows) != 1 || text(rows[0].Name) != menuName || text(rows[0].Path) != menuPath ||
		!enabled(rows[0].Status) || rows[0].DeletedAt != nil {
		return 0, ErrConflict
	}
	return rows[0].ID, nil
}

// linkMenu 权限与菜单的有效关联不存在时建立，已存在的直接复用。
func (s *seeding) linkMenu(ctx context.Context, cat catalog) error {
	ok, err := s.tx.PermissionMenu.Query().Where(permissionmenu.PermissionID(cat.permission),
		permissionmenu.MenuID(cat.menu), permissionmenu.DeletedAtIsNil()).Exist(ctx)
	// 关联已存在或查询失败时都不再写入。
	if err != nil || ok {
		return err
	}
	return s.tx.PermissionMenu.Create().SetPermissionID(cat.permission).SetMenuID(cat.menu).Exec(ctx)
}

// linkRole 本企业角色与权限的允许关联不存在时建立；已存在的须为启用且未删除的允许关联。
func (s *seeding) linkRole(ctx context.Context, cat catalog) error {
	in := s.in
	rows, err := s.tx.RolePermission.Query().Where(rolepermission.TenantID(in.TenantID), rolepermission.RoleID(in.RoleID),
		rolepermission.PermissionID(cat.permission)).All(ctx)
	// 无法核实既有关联时不写入。
	if err != nil {
		return err
	}
	// 已有拒绝、停用或重复的关联时不接管，也不补第二条。
	if len(rows) > 1 || (len(rows) == 1 && !allowed(rows[0])) {
		return ErrConflict
	}
	if len(rows) == 1 {
		return nil
	}
	return s.tx.RolePermission.Create().SetTenantID(in.TenantID).SetRoleID(in.RoleID).
		SetPermissionID(cat.permission).SetEffect(rolepermission.EffectAllow).SetStatus(rolepermission.StatusOn).Exec(ctx)
}

// allowed 角色权限关联须为启用、未删除的允许关联。
func allowed(row *ent.RolePermission) bool {
	return row.Effect != nil && *row.Effect == rolepermission.EffectAllow && enabled(row.Status) && row.DeletedAt == nil
}

// enabled 可选的启用状态枚举存在且为 ON。
func enabled[T ~string](status *T) bool {
	return status != nil && *status == T("ON")
}

// text 可空文本为空值时按空串比较。
func text(value *string) string {
	if value == nil {
		return ""
	}
	return *value
}
