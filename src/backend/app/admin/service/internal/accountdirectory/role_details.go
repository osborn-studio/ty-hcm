// 当前页角色名称通过成员关联、平台角色和企业扩展三次批量读取。
package accountdirectory

import (
	"context"
	"sort"

	"go-wind-admin/app/admin/service/internal/assignmenttime"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmroleprofile"
	"go-wind-admin/app/admin/service/internal/data/ent/membershiprole"
	"go-wind-admin/app/admin/service/internal/data/ent/role"
)

// loadRoleNames 批量装配当前页各成员的有效角色名称。
func loadRoleNames(ctx context.Context, db *ent.Client, scope Scope, loaded *facts) error {
	links, err := db.MembershipRole.Query().Where(membershiprole.TenantID(scope.TenantID),
		membershiprole.MembershipIDIn(memberIDs(loaded.members)...), assignmenttime.Current(scope.At, scope.BookID)).All(ctx)
	// 成员角色读取失败时不展示角色。
	if err != nil {
		return err
	}
	names, err := validRoleNames(ctx, db, scope, links)
	// 角色目录读取失败时不展示角色。
	if err != nil {
		return err
	}
	appendRoleNames(loaded, links, names)
	return nil
}

// memberIDs 提取当前页成员标识。
func memberIDs(members map[uint32]*ent.Membership) []uint32 {
	ids := make([]uint32, 0, len(members))
	// 歧义成员不参与后续详情装配。
	for _, m := range members {
		if m != nil {
			ids = append(ids, m.ID)
		}
	}
	return ids
}

// validRoleNames 批量筛出平台及企业扩展均有效的角色。
func validRoleNames(ctx context.Context, db *ent.Client, scope Scope, links []*ent.MembershipRole) (map[uint32]string, error) {
	ids := linkedRoleIDs(links)
	names := map[uint32]string{}
	// 当前页没有角色关联时不查询角色目录。
	if len(ids) == 0 {
		return names, nil
	}
	roles, err := db.Role.Query().Where(role.TenantID(scope.TenantID), role.IDIn(ids...),
		role.DeletedAtIsNil(), role.StatusEQ(role.StatusOn)).All(ctx)
	// 平台角色读取失败时中止。
	if err != nil {
		return nil, err
	}
	enabled, err := enabledRoleProfiles(ctx, db, scope, ids)
	// 企业角色扩展读取失败时中止。
	if err != nil {
		return nil, err
	}
	// 仅保留平台与扩展均有效的角色名称。
	for _, r := range roles {
		if enabled[r.ID] {
			names[r.ID] = text(r.Name)
		}
	}
	return names, nil
}

// linkedRoleIDs 去重提取当前页关联的角色标识。
func linkedRoleIDs(links []*ent.MembershipRole) []uint32 {
	seen := map[uint32]bool{}
	ids := []uint32{}
	// 对当前页角色主键去重。
	for _, link := range links {
		// 忽略空引用及已提取角色。
		if link.RoleID != nil && !seen[*link.RoleID] {
			seen[*link.RoleID] = true
			ids = append(ids, *link.RoleID)
		}
	}
	return ids
}

// enabledRoleProfiles 批量读取启用且未归档的企业角色扩展。
func enabledRoleProfiles(ctx context.Context, db *ent.Client, scope Scope, ids []uint32) (map[uint32]bool, error) {
	profiles, err := db.HcmRoleProfile.Query().Where(hcmroleprofile.TenantID(int64(scope.TenantID)),
		hcmroleprofile.IDIn(memberEpochIDs(ids)...), hcmroleprofile.State("ENABLED"), hcmroleprofile.ArchivedAtIsNil()).All(ctx)
	enabled := map[uint32]bool{}
	// 按平台角色主键建立有效扩展集合。
	for _, p := range profiles {
		enabled[uint32(p.ID)] = true
	}
	return enabled, err
}

// appendRoleNames 将有效角色按当前页成员归集并稳定排序。
func appendRoleNames(loaded *facts, links []*ent.MembershipRole, names map[uint32]string) {
	// 按成员主键归集有效角色名称。
	for _, link := range links {
		// 空引用和无效角色不进入结果。
		if link.MembershipID != nil && link.RoleID != nil && names[*link.RoleID] != "" {
			loaded.roles[*link.MembershipID] = append(loaded.roles[*link.MembershipID], names[*link.RoleID])
		}
	}
	// 对每个成员的角色名称排序，保证输出稳定。
	for id := range loaded.roles {
		sort.Strings(loaded.roles[id])
	}
}
