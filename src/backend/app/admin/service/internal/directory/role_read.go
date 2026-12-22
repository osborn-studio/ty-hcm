// 通用角色列表沿用 Holo 的角色与权限点模型，并将关联回读改为按页批量加载。
package directory

import (
	"context"
	"strings"
	"time"

	api "go-wind-admin/api/gen/go/identity/service/v1"
	// 用户成员与角色读取沿用登录有效期规则。
	"go-wind-admin/app/admin/service/internal/assignmenttime"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/membership"
	"go-wind-admin/app/admin/service/internal/data/ent/membershiprole"
	"go-wind-admin/app/admin/service/internal/data/ent/role"
	"go-wind-admin/app/admin/service/internal/data/ent/rolepermission"
)

// tenantRoles 仅在本客户的组织目录内检索企业角色。
func tenantRoles(db *ent.Client, tenant uint32) *ent.RoleQuery {
	return db.Role.Query().Where(role.TenantID(tenant), role.TypeEQ(role.TypeTenant), role.DeletedAtIsNil())
}

// roleItem 读取通用目录字段，保护标识由服务端确定。
func roleItem(r *ent.Role) *api.DirectoryItem {
	return &api.DirectoryItem{Id: r.ID, Code: orgValue(r.Code), Name: orgValue(r.Name),
		SortOrder: orgValue(r.SortOrder), Description: orgValue(r.Description), Status: string(orgValue(r.Status)),
		Protected: orgValue(r.IsProtected), Type: string(orgValue(r.Type))}
}

// listRoles 与 Holo 角色目录保持相同排序规则，先筛选本企业再分页。
func listRoles(ctx context.Context, db *ent.Client, tenant uint32, q *api.DirectoryQuery) (*api.DirectoryList, error) {
	query := tenantRoles(db, tenant)
	if q.Status != "" {
		query.Where(role.StatusEQ(role.Status(q.Status)))
	}
	if k := strings.TrimSpace(q.Keyword); k != "" {
		query.Where(role.Or(role.NameContainsFold(k), role.CodeContainsFold(k)))
	}
	rows, err := query.Order(role.BySortOrder(), role.ByID()).All(ctx)
	if err != nil {
		return nil, err
	}
	return rolePage(ctx, db, roleItems(rows, q), tenant)
}

// roleItems 按服务端分页构造可见记录。
func roleItems(rows []*ent.Role, q *api.DirectoryQuery) *api.DirectoryList {
	items := make([]*api.DirectoryItem, 0, len(rows))
	for _, r := range rows {
		items = append(items, roleItem(r))
	}
	return pageRows(items, q)
}

// rolePage 分页后只加载当前页权限与成员。
func rolePage(ctx context.Context, db *ent.Client, page *api.DirectoryList, tenant uint32) (*api.DirectoryList, error) {
	if err := roleRelations(ctx, db, tenant, page.Items); err != nil {
		return nil, err
	}
	return page, nil
}

// roleBatch 保留批量查询所需的本企业稳定标识。
type roleBatch struct {
	tenant uint32                        // 当前企业
	ids    []uint32                      // 当前页的角色编号
	rows   map[uint32]*api.DirectoryItem // 待补齐的角色
}

// roleRelations 将两类关联挂到同一组可见角色。
func roleRelations(ctx context.Context, db *ent.Client, tenant uint32, items []*api.DirectoryItem) error {
	if len(items) == 0 {
		return nil
	}
	ids, rows := indexItems(items)
	b := roleBatch{tenant: tenant, ids: ids, rows: rows}
	if err := b.permissions(ctx, db); err != nil {
		return err
	}
	return b.members(ctx, db)
}

// permissions 只显示目录允许维护的动作，不把其他系统权限作为可分配权限。
func (b roleBatch) permissions(ctx context.Context, db *ent.Client) error {
	catalog, err := permissionCatalog(ctx, db)
	if err != nil {
		return err
	}
	visible := map[uint32]bool{}
	for _, item := range catalog {
		visible[item.Id] = true
	}
	// 将确认可见的授权限定在当前目录。
	links, err := permissionLinks(ctx, db, b.tenant, b.ids)
	if err != nil {
		return err
	}
	b.attachPermissions(links, visible)
	return nil
}

// attachPermissions 忽略停用和显式拒绝。拒绝判断由实时鉴权负责。
func (b roleBatch) attachPermissions(links []*ent.RolePermission, visible map[uint32]bool) {
	for _, link := range links {
		row := b.rows[*link.RoleID]
		if visible[*link.PermissionID] && orgValue(link.Effect) == rolepermission.EffectAllow {
			row.PermissionIds = append(row.PermissionIds, *link.PermissionID)
		}
	}
}

// members 回读当前页角色下账号编号，排除无效成员。
func (b roleBatch) members(ctx context.Context, db *ent.Client) error {
	links, err := db.MembershipRole.Query().Where(membershiprole.TenantID(b.tenant), membershiprole.RoleIDIn(b.ids...),
		assignmenttime.Current(time.Now().UTC(), 0)).Order(membershiprole.ByMembershipID()).All(ctx)
	if err != nil || len(links) == 0 {
		return err
	}
	ids := make([]uint32, 0, len(links))
	for _, l := range links {
		ids = append(ids, *l.MembershipID)
	}
	// 仅保留角色当前有效的关联成员。
	rows, err := activeMembers(db, b.tenant).Where(membership.IDIn(ids...)).All(ctx)
	if err != nil {
		return err
	}
	b.attachMembers(links, rows)
	return nil
}

// attachMembers Holo 关系表以成员为键，管理端展示账号编号。
func (b roleBatch) attachMembers(links []*ent.MembershipRole, rows []*ent.Membership) {
	users := map[uint32]uint32{}
	for _, m := range rows {
		users[m.ID] = orgValue(m.UserID)
	}
	for _, l := range links {
		row := b.rows[*l.RoleID]
		if uid := users[*l.MembershipID]; uid != 0 {
			row.MemberIds = append(row.MemberIds, uid)
		}
	}
}
