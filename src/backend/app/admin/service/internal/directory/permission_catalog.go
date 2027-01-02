// Holo 权限点、角色授权及管理菜单投影。复用平台表，限定本次通用目录范围。
package directory

import (
	"context"
	"slices"
	"strings"
	"time"

	api "go-wind-admin/api/gen/go/identity/service/v1"
	// 企业授权使用平台的有效期和关系定义。
	"go-wind-admin/app/admin/service/internal/assignmenttime"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/membership"
	"go-wind-admin/app/admin/service/internal/data/ent/membershiprole"
	"go-wind-admin/app/admin/service/internal/data/ent/permission"
	"go-wind-admin/app/admin/service/internal/data/ent/role"
	"go-wind-admin/app/admin/service/internal/data/ent/rolepermission"
	"go-wind-admin/app/admin/service/internal/data/ent/user"
	"go-wind-admin/app/admin/service/internal/identity"
)

// directoryPermission 定义通用管理的可用菜单和操作。
type directoryPermission struct {
	code string // 服务端稳定编码
	name string // 目录显示名
}

// directoryCatalog 定义可读取、可维护的授权项。平台管理和行业权限均不列入。
var directoryCatalog = []directoryPermission{
	{"directory:org:read", "组织管理 · 查看"}, {"directory:org:write", "组织管理 · 维护"},
	{"directory:position:read", "岗位管理 · 查看"}, {"directory:position:write", "岗位管理 · 维护"},
	{"directory:user:read", "用户管理 · 查看"}, {"directory:user:write", "用户管理 · 维护"},
	{"directory:role:read", "角色管理 · 查看"}, {"directory:role:write", "角色管理 · 维护"},
}

// catalogQuery 只选择通用目录的八个权限点。
func catalogQuery(db *ent.Client) *ent.PermissionQuery {
	codes := make([]string, 0, len(directoryCatalog))
	for _, item := range directoryCatalog {
		codes = append(codes, item.code)
	}
	return db.Permission.Query().Where(permission.CodeIn(codes...))
}

// SeedPermissions 只补建缺失的权限点，不修改已停用配置，不为用户自动授权。
func SeedPermissions(ctx context.Context, db *ent.Client) error {
	rows, err := catalogQuery(db).All(ctx)
	if err != nil {
		return err
	}
	existing := map[string]bool{}
	for _, row := range rows {
		existing[*row.Code] = true
	}
	return seedCatalog(ctx, db, existing)
}

// seedCatalog 一次批量写入新增权限点。
func seedCatalog(ctx context.Context, db *ent.Client, existing map[string]bool) error {
	create := make([]*ent.PermissionCreate, 0, len(directoryCatalog))
	for _, item := range directoryCatalog {
		if !existing[item.code] {
			create = append(create, db.Permission.Create().SetCode(item.code).SetName(item.name).SetStatus(permission.StatusOn))
		}
	}
	if len(create) == 0 {
		return nil
	}
	return db.Permission.CreateBulk(create...).Exec(ctx)
}

// permissionCatalog 根据有效权限点构造菜单和操作树。
func permissionCatalog(ctx context.Context, db *ent.Client) ([]*api.DirectoryItem, error) {
	rows, err := catalogQuery(db).Where(permission.DeletedAtIsNil(), permission.StatusEQ(permission.StatusOn)).All(ctx)
	if err != nil {
		return nil, err
	}
	items := map[string]*api.DirectoryItem{}
	for _, r := range rows {
		items[*r.Code] = &api.DirectoryItem{Id: r.ID, Code: *r.Code, Name: *r.Name, Status: "ON", Type: "MENU"}
	}
	return buildPermissionTree(items), nil
}

// buildPermissionTree 缺少可用父菜单的操作不可展示或分配。
func buildPermissionTree(items map[string]*api.DirectoryItem) []*api.DirectoryItem {
	out := make([]*api.DirectoryItem, 0, len(items))
	for _, def := range directoryCatalog {
		row := items[def.code]
		if row == nil {
			continue
		}
		// 每项维护均挂到对应目录的查看菜单上。
		if strings.HasSuffix(def.code, ":write") {
			parent := items[strings.TrimSuffix(def.code, "write")+"read"]
			if parent == nil {
				continue
			}
			row.ParentId, row.Type = parent.Id, "ACTION"
		}
		out = append(out, row)
	}
	return out
}

// listPermissions 租户上下文已由上层认证，白名单权限点在平台共用。
func listPermissions(ctx context.Context, db *ent.Client, tenant uint32, q *api.DirectoryQuery) (*api.DirectoryList, error) {
	if tenant == 0 {
		return nil, ErrForbidden
	}
	items, err := permissionCatalog(ctx, db)
	if err != nil {
		return nil, err
	}
	// 先过滤再分页，统计与实际结果一致。
	needle := strings.ToLower(strings.TrimSpace(q.Keyword))
	visible := slices.DeleteFunc(items, func(row *api.DirectoryItem) bool {
		return q.Status != "" && q.Status != row.Status || !strings.Contains(strings.ToLower(row.Name+" "+row.Code), needle)
	})
	return pageRows(visible, q), nil
}

// Codes 使用身份服务已核准的角色编码，按本企业启用角色实时回查目录授权。
func Codes(ctx context.Context, db *ent.Client, a identity.Actor) ([]string, error) {
	_, codes, err := resolveView(ctx, db, a)
	return codes, err
}

// resolveView 每次在同一快照内核对所选组织和有效目录权限。
func resolveView(ctx context.Context, db *ent.Client, a identity.Actor) (directoryView, []string, error) {
	v, err := viewFor(ctx, db, a)
	if err != nil {
		return v, nil, err
	}
	codes, err := accessCodes(ctx, db, a)
	return v, v.restrict(organizerCodes(a, codes)), err
}

// organizerCodes 分账套的企业里组织只由系统管理员维护，其他人的角色勾了组织维护也不生效，避免没有逐店范围的改动。
func organizerCodes(a identity.Actor, codes []string) []string {
	if !a.SelectionEnabled || a.Admin {
		return codes
	}
	return slices.DeleteFunc(codes, func(code string) bool { return code == "directory:org:write" })
}

// accessCodes 获取账套内有效目录码。
func accessCodes(ctx context.Context, db *ent.Client, a identity.Actor) ([]string, error) {
	if !a.ContextCurrent() {
		return nil, nil
	}
	if err := checkCurrentMember(ctx, db, a); err != nil {
		return nil, err
	}
	catalog, err := permissionCatalog(ctx, db)
	if err != nil {
		return nil, err
	}
	if a.Admin {
		return catalogCodes(catalog), nil
	}
	return memberCodes(ctx, db, a, catalog)
}

// memberCodes 按角色稳定编号回查最新授权，禁用关联不得取得菜单。
func memberCodes(ctx context.Context, db *ent.Client, a identity.Actor, catalog []*api.DirectoryItem) ([]string, error) {
	ids, err := currentRoleIDs(ctx, db, a)
	if err != nil || len(ids) == 0 {
		return nil, err
	}
	links, err := permissionLinks(ctx, db, a.TenantID, ids)
	if err != nil {
		return nil, err
	}
	return effectiveCodes(catalog, links), nil
}

// currentRoleIDs 认证后再次核验同企业、同成员关系，阻断等待期间的撤权。
func currentRoleIDs(ctx context.Context, db *ent.Client, a identity.Actor) ([]uint32, error) {
	if len(a.Roles) == 0 {
		return nil, nil
	}
	var ids []uint32
	err := db.MembershipRole.Query().Where(membershiprole.TenantID(a.TenantID),
		membershiprole.MembershipID(a.MembershipID), assignmenttime.Current(time.Now().UTC(), a.BookID)).
		Select(membershiprole.FieldRoleID).Scan(ctx, &ids)
	if err != nil || len(ids) == 0 {
		return nil, err
	}
	// 稳定编号和有效角色码必须同时匹配。
	return db.Role.Query().Where(role.TenantID(a.TenantID), role.TypeEQ(role.TypeTenant),
		role.IDIn(ids...), role.CodeIn(a.Roles...), role.DeletedAtIsNil(), role.StatusEQ(role.StatusOn)).IDs(ctx)
}

// permissionLinks 一次加载所选角色的有效请求，不在遍历中访问数据库。
func permissionLinks(ctx context.Context, db *ent.Client, tenant uint32, ids []uint32) ([]*ent.RolePermission, error) {
	return db.RolePermission.Query().Where(rolepermission.TenantIDEQ(tenant), rolepermission.RoleIDIn(ids...),
		rolepermission.StatusEQ(rolepermission.StatusOn), rolepermission.DeletedAtIsNil()).Order(ent.Asc(rolepermission.FieldPermissionID)).All(ctx)
}

// effectiveCodes 多角色合并时，任一拒绝项覆盖同一权限点的允许项。
func effectiveCodes(catalog []*api.DirectoryItem, links []*ent.RolePermission) []string {
	allowed := map[uint32][]uint32{}
	denied := map[uint32]bool{}
	for _, row := range links {
		id := *row.PermissionID
		if orgValue(row.Effect) == rolepermission.EffectAllow {
			allowed[id] = append(allowed[id], *row.RoleID)
		} else {
			denied[id] = true
		}
	}
	return grantCodes(catalog, allowed, denied)
}

// grantCodes 维护权限和查看菜单必须同属一个角色，显式拒绝任何一项即不提供按钮。
func grantCodes(catalog []*api.DirectoryItem, allowed map[uint32][]uint32, denied map[uint32]bool) []string {
	codes := make([]string, 0, len(catalog))
	// 只有在同一个角色上同时满足条件才加入返回集。
	for _, item := range catalog {
		if denied[item.Id] || denied[item.ParentId] {
			continue
		}
		for _, rid := range allowed[item.Id] {
			if item.ParentId == 0 || slices.Contains(allowed[item.ParentId], rid) {
				codes = append(codes, item.Code)
				break
			}
		}
	}
	return codes
}

// catalogCodes 仅给已有独立管理资格的账号提供本期目录范围。
func catalogCodes(catalog []*api.DirectoryItem) []string {
	out := make([]string, 0, len(catalog))
	for _, item := range catalog {
		out = append(out, item.Code)
	}
	return out
}

// checkCurrentMember 再验有效成员和账号状态，身份、管理员资格由统一登录服务核查。
func checkCurrentMember(ctx context.Context, db *ent.Client, a identity.Actor) error {
	if a.TenantID == 0 || a.MembershipID == 0 || a.UserID == 0 {
		return ErrForbidden
	}
	active, err := db.User.Query().Where(user.TenantID(a.TenantID), user.ID(a.UserID), user.StatusEQ(user.StatusNormal), user.DeletedAtIsNil()).Exist(ctx)
	if err != nil {
		return err
	}
	if !active {
		return ErrForbidden
	}
	// 身份可能在认证后、当前请求开始前失效。
	ok, err := activeMembers(db, a.TenantID).Where(membership.ID(a.MembershipID), membership.UserID(a.UserID)).Exist(ctx)
	if err == nil && !ok {
		return ErrForbidden
	}
	return err
}

// activeMembers 按成员状态和半开有效期取本企业可用成员。
func activeMembers(db *ent.Client, tenant uint32) *ent.MembershipQuery {
	now := time.Now().UTC()
	return db.Membership.Query().Where(membership.TenantID(tenant), membership.StatusEQ(membership.StatusActive), membership.DeletedAtIsNil(),
		membership.Or(membership.StartAtIsNil(), membership.StartAtLTE(now)), membership.Or(membership.EndAtIsNil(), membership.EndAtGT(now)))
}
