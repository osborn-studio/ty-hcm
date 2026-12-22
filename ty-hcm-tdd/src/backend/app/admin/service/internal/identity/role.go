// 企业角色只用于提供基础上下文，业务权限另按具体对象验证。
package identity

import (
	"context"
	"go-wind-admin/app/admin/service/internal/adminscope"
	"slices"

	"go-wind-admin/app/admin/service/internal/assignmenttime"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmroleprofile"
	"go-wind-admin/app/admin/service/internal/data/ent/membershiprole"
	"go-wind-admin/app/admin/service/internal/data/ent/role"
)

// roles 连续批量读取成员分配、平台角色与企业角色状态。
func (m *Manager) roles(ctx context.Context, a Actor) (Actor, error) {
	// 无有效成员只返回受限账号。
	if a.MembershipID == 0 {
		return a, nil
	}
	ids, err := m.granted(ctx, a)
	// 分配缺失时不授予角色。
	if err != nil {
		return Actor{}, queryError(err)
	}
	// 未授权时无需继续查询。
	if len(ids) == 0 {
		return a, nil
	}
	return m.roleRows(ctx, a, ids)
}

// roleRows 限制在平台已启用且属于本企业的角色。
func (m *Manager) roleRows(ctx context.Context, a Actor, ids []uint32) (Actor, error) {
	rows, err := m.db.Role.Query().Where(role.TenantIDEQ(a.TenantID), role.IDIn(ids...), role.DeletedAtIsNil(),
		role.StatusEQ(role.StatusOn), role.TypeEQ(role.TypeTenant)).All(ctx)
	// 平台角色读取异常时停止认证。
	if err != nil {
		return Actor{}, queryError(err)
	}
	return m.enabled(ctx, a, rows)
}

// granted 仅查当前企业、当前成员在有效期内的角色标识。
func (m *Manager) granted(ctx context.Context, a Actor) ([]uint32, error) {
	now := m.now()
	var ids []uint32
	err := m.db.MembershipRole.Query().Where(membershiprole.MembershipIDEQ(a.MembershipID),
		membershiprole.TenantIDEQ(a.TenantID), assignmenttime.Current(now, a.BookID), membershiprole.RoleIDGT(0)).
		Select(membershiprole.FieldRoleID).Scan(ctx, &ids)
	return ids, err
}

// roleIndex 批量按角色标识关联扩展。
func roleIndex(rows []*ent.Role) ([]int64, map[int64]*ent.Role) {
	ids := make([]int64, 0, len(rows))
	index := make(map[int64]*ent.Role, len(rows))
	// 使用稳定的角色标识关联。
	for _, r := range rows {
		ids = append(ids, int64(r.ID))
		index[int64(r.ID)] = r
	}
	return ids, index
}

// enabled 联合平台和企业状态判定，忽略孤立关系和归档项。
func (m *Manager) enabled(ctx context.Context, a Actor, rows []*ent.Role) (Actor, error) {
	ids, index := roleIndex(rows)
	// 缺少有效角色时不再查询扩展表。
	if len(ids) == 0 {
		return a, nil
	}
	profiles, err := m.db.HcmRoleProfile.Query().Where(hcmroleprofile.IDIn(ids...),
		hcmroleprofile.TenantIDEQ(int64(a.TenantID)), hcmroleprofile.StateEQ("ENABLED"), hcmroleprofile.ArchivedAtIsNil()).All(ctx)
	// 查询异常不允许使用部分结果。
	if err != nil {
		return Actor{}, queryError(err)
	}
	// 只接受通过双重验证的角色。
	for _, p := range profiles {
		a.addRole(index[p.ID], p.Kind)
	}
	return m.completeRoles(ctx, a, rows)
}

// completeRoles 先验证目录和平台预设，再核对账套。授权异常不得保留部分结果。
func (m *Manager) completeRoles(ctx context.Context, a Actor, rows []*ent.Role) (Actor, error) {
	if a.Admin {
		if err := m.management(ctx, &a, rows); err != nil {
			if m.selection {
				return Actor{}, ErrBookUnavailable
			}
			return Actor{}, queryError(err)
		}
	}
	slices.Sort(a.Roles)
	a.Roles = slices.Compact(a.Roles)
	return a, nil
}

// addRole 平台管理能力同时依赖稳定编码、保护属性和预设记录。
func (a *Actor) addRole(r *ent.Role, kind string) {
	// 无法识别的角色不提供任何能力。
	if r == nil || r.Code == nil || *r.Code == "" || kind != "PRESET" && kind != "CUSTOM" {
		return
	}
	// 自定义角色即使编码冲突也不得提供管理能力。
	if *r.Code == "platform:admin" {
		// 企业受保护预设不可由其他角色替代。
		if kind != "PRESET" || r.IsProtected == nil || !*r.IsProtected {
			return
		}
		a.Admin = true
	}
	a.Roles = append(a.Roles, *r.Code)
}

// management 多账套未选择或缺失实际范围时只允许受限登录。
func (m *Manager) management(ctx context.Context, a *Actor, rows []*ent.Role) error {
	var id uint32
	// 上层已确认唯一的受保护预设，稳定编码在企业内唯一。
	for _, r := range rows {
		if r.Code != nil && *r.Code == "platform:admin" {
			id = r.ID
			break
		}
	}
	s := adminscope.Subject{TenantID: a.TenantID, UserID: a.UserID, MembershipID: a.MembershipID, RoleID: id}
	books, err := adminscope.Active(ctx, m.db, s, m.now())
	// 查证失败不能把临时故障误报为尚未分配。
	if err != nil {
		return err
	}
	m.applyManagement(a, books)
	return nil
}

// applyManagement 旧模式只保留唯一管理账套，新模式先收集候选再决定当前权限。
func (m *Manager) applyManagement(a *Actor, books []adminscope.Book) {
	if !m.selection {
		a.applyBooks(books)
		return
	}
	for _, book := range books {
		a.Books = append(a.Books, BookOption{ID: book.ID, Name: book.Name, Admin: true})
	}
}

// applyBooks 多个相同角色的候选账套不允许自动切换，普通成员不调用本方法。
func (a *Actor) applyBooks(books []adminscope.Book) {
	a.Admin = len(books) == 1
	// 没有唯一管理范围不返回管理角色入口。
	if a.Admin {
		a.BookID = books[0].ID
		a.ManagementBookName = books[0].Name
		a.ManagementState = "ACTIVE"
	} else {
		a.ManagementState = "UNASSIGNED"
		// 禁止把多个可选账套当作无范围或默认取首条。
		if len(books) > 1 {
			a.ManagementState = "SELECTION_REQUIRED"
		}
		a.Roles = slices.DeleteFunc(a.Roles, func(code string) bool { return code == "platform:admin" })
	}
}
