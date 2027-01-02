// Holo 用户目录按组织分支检索，平台成员的各项归属统一在本企业回读。
package directory

import (
	"context"
	"strings"
	"time"

	api "go-wind-admin/api/gen/go/identity/service/v1"
	"go-wind-admin/app/admin/service/internal/assignmenttime"
	"go-wind-admin/app/admin/service/internal/data/ent"
	// 以平台成员键聚合组织、岗位和角色。
	"go-wind-admin/app/admin/service/internal/data/ent/membership"
	"go-wind-admin/app/admin/service/internal/data/ent/membershiporgunit"
	"go-wind-admin/app/admin/service/internal/data/ent/membershipposition"
	"go-wind-admin/app/admin/service/internal/data/ent/membershiprole"
	"go-wind-admin/app/admin/service/internal/data/ent/predicate"
	"go-wind-admin/app/admin/service/internal/data/ent/role"
	"go-wind-admin/app/admin/service/internal/data/ent/user"
)

// listUsers 使用认证企业、关键词与分支同时限定结果，汇总数与列表使用相同筛选条件。
func listUsers(ctx context.Context, db *ent.Client, tenant uint32, q *api.DirectoryQuery) (*api.DirectoryList, error) {
	s := userSearch{tenant: tenant, query: q, contacts: true}
	query := s.start(db)
	if q.OrgUnitId != 0 {
		ids, err := branchUsers(ctx, db, tenant, q.OrgUnitId)
		if err != nil {
			return nil, err
		}
		query.Where(user.IDIn(ids...))
	}
	return s.page(ctx, db, query)
}

// userSearch 一次用户查询的企业和筛选条件。
type userSearch struct {
	tenant   uint32              // 当前企业
	query    *api.DirectoryQuery // 页面提交的筛选
	contacts bool                // 关键词是否也对手机和邮箱
}

// start 先按状态和关键词筛选，统一匹配用户名和姓名，能看联系方式的人还可以按联系方式查。
func (s userSearch) start(db *ent.Client) *ent.UserQuery {
	query := db.User.Query().Where(user.TenantID(s.tenant), user.DeletedAtIsNil())
	if s.query.Status != "" {
		query.Where(user.StatusEQ(user.Status(s.query.Status)))
	}
	if k := strings.TrimSpace(s.query.Keyword); k != "" {
		match := []predicate.User{user.UsernameContainsFold(k), user.RealnameContainsFold(k)}
		if s.contacts {
			match = append(match, user.MobileContainsFold(k), user.EmailContainsFold(k))
		}
		query.Where(user.Or(match...))
	}
	return query
}

// page 分页前先确定用户集合，再补齐当前页的归属。
func (s userSearch) page(ctx context.Context, db *ent.Client, query *ent.UserQuery) (*api.DirectoryList, error) {
	rows, err := query.Order(user.ByID()).All(ctx)
	if err != nil {
		return nil, err
	}
	return userPage(ctx, db, s.tenant, pageRows(userItems(rows), s.query))
}

// branchUsers 先展开组织分支，再取这些组织里的人。
func branchUsers(ctx context.Context, db *ent.Client, tenant, org uint32) ([]uint32, error) {
	branch, err := orgBranchIDs(ctx, db, tenant, org)
	if err != nil {
		return nil, err
	}
	return orgUsers(ctx, db, tenant, branch)
}

// orgUsers 复用 Holo 先查组织关联，再定位平台成员和账号的顺序。
func orgUsers(ctx context.Context, db *ent.Client, tenant uint32, orgs []uint32) ([]uint32, error) {
	links, err := memberOrgs(db, tenant).Where(membershiporgunit.OrgUnitIDIn(orgs...)).All(ctx)
	if err != nil || len(links) == 0 {
		return nil, err
	}
	members := make([]uint32, 0, len(links))
	for _, link := range links {
		members = append(members, *link.MembershipID)
	}
	// 只关联企业内的有效成员。
	var ids []uint32
	err = activeMembers(db, tenant).Where(membership.IDIn(members...)).Select(membership.FieldUserID).Scan(ctx, &ids)
	return ids, err
}

// userItems 只回读用户可见的通用资料，不载入任何凭据。
func userItems(rows []*ent.User) []*api.DirectoryItem {
	items := make([]*api.DirectoryItem, 0, len(rows))
	for _, r := range rows {
		items = append(items, &api.DirectoryItem{Id: r.ID, Username: orgValue(r.Username), Name: orgValue(r.Realname),
			Realname: orgValue(r.Realname), Phone: orgValue(r.Mobile), Email: orgValue(r.Email),
			Description: orgValue(r.Description), Status: string(orgValue(r.Status))})
	}
	return items
}

// memberBatch 使用成员编号一次性回填当前页的三类关系。
type memberBatch struct {
	tenant uint32                        // 当前企业
	ids    []uint32                      // 查询所需成员
	users  map[uint32]*api.DirectoryItem // 成员到展示行
}

// userPage 批量将账号编号映射到当前有效成员。
func userPage(ctx context.Context, db *ent.Client, tenant uint32, page *api.DirectoryList) (*api.DirectoryList, error) {
	if len(page.Items) == 0 {
		return page, nil
	}
	uids, rows := indexItems(page.Items)
	members, err := activeMembers(db, tenant).Where(membership.UserIDIn(uids...)).All(ctx)
	if err != nil {
		return nil, err
	}
	// 目录关系按成员编号回填。
	b := memberBatch{tenant: tenant, users: map[uint32]*api.DirectoryItem{}}
	for _, m := range members {
		b.ids = append(b.ids, m.ID)
		b.users[m.ID] = rows[*m.UserID]
	}
	if err = b.populate(ctx, db); err != nil {
		return nil, err
	}
	return page, nil
}

// indexItems 复用当前页标识与回填目标。
func indexItems(items []*api.DirectoryItem) ([]uint32, map[uint32]*api.DirectoryItem) {
	ids := make([]uint32, 0, len(items))
	rows := map[uint32]*api.DirectoryItem{}
	for _, item := range items {
		ids = append(ids, item.Id)
		rows[item.Id] = item
	}
	return ids, rows
}

// populate 将多组织、岗位和角色以稳定顺序返回。
func (b memberBatch) populate(ctx context.Context, db *ent.Client) error {
	if len(b.ids) == 0 {
		return nil
	}
	orgs, err := memberOrgs(db, b.tenant).Where(membershiporgunit.MembershipIDIn(b.ids...)).Order(membershiporgunit.ByID()).All(ctx)
	if err != nil {
		return err
	}
	for _, r := range orgs {
		row := b.users[*r.MembershipID]
		row.OrgUnitIds = append(row.OrgUnitIds, *r.OrgUnitID)
	}
	// 完成组织后分别补充岗位与角色。
	if err := b.positions(ctx, db); err != nil {
		return err
	}
	return b.roles(ctx, db)
}

// positions 批量回填当前页岗位。
func (b memberBatch) positions(ctx context.Context, db *ent.Client) error {
	positions, err := memberPositions(db, b.tenant).Where(membershipposition.MembershipIDIn(b.ids...)).Order(membershipposition.ByID()).All(ctx)
	if err != nil {
		return err
	}
	for _, r := range positions {
		row := b.users[*r.MembershipID]
		row.PositionIds = append(row.PositionIds, *r.PositionID)
		// 主岗由 Holo 明确标记，不以列表顺序或岗位名称推测。
		if orgValue(r.IsPrimary) {
			row.PrimaryPositionId = *r.PositionID
		}
	}
	return nil
}

// roles 受保护身份不能通过通用页面修改成员角色集合。
func (b memberBatch) roles(ctx context.Context, db *ent.Client) error {
	links, err := db.MembershipRole.Query().Where(membershiprole.TenantID(b.tenant), membershiprole.MembershipIDIn(b.ids...),
		assignmenttime.Current(time.Now().UTC(), 0)).Order(membershiprole.ByID()).All(ctx)
	if err != nil || len(links) == 0 {
		return err
	}
	ids := make([]uint32, 0, len(links))
	for _, r := range links {
		ids = append(ids, *r.RoleID)
	}
	// 不使用页面传入的保护标志。
	rows, err := tenantRoles(db, b.tenant).Where(role.IDIn(ids...)).All(ctx)
	if err != nil {
		return err
	}
	return b.fillRoles(links, rows)
}

// fillRoles 合并有效关联，异常的跨租户数据不得默认为可写。
func (b memberBatch) fillRoles(links []*ent.MembershipRole, rows []*ent.Role) error {
	protected := map[uint32]bool{}
	for _, r := range rows {
		protected[r.ID] = orgValue(r.IsProtected)
	}
	// 按实际分配身份保护用户，缺失关联对象时拒绝编辑。
	for _, r := range links {
		locked, found := protected[*r.RoleID]
		if !found {
			return ErrConflict
		}
		row := b.users[*r.MembershipID]
		row.RoleIds = append(row.RoleIds, *r.RoleID)
		row.Protected = row.Protected || locked
	}
	return nil
}

// memberOrgs 为组织筛选和关系回读提供一致的有效期判断。
func memberOrgs(db *ent.Client, tenant uint32) *ent.MembershipOrgUnitQuery {
	now := time.Now().UTC()
	return db.MembershipOrgUnit.Query().Where(membershiporgunit.TenantID(tenant),
		membershiporgunit.DeletedAtIsNil(), membershiporgunit.StatusEQ(membershiporgunit.StatusActive),
		membershiporgunit.Or(membershiporgunit.StartAtIsNil(), membershiporgunit.StartAtLTE(now)),
		membershiporgunit.Or(membershiporgunit.EndAtIsNil(), membershiporgunit.EndAtGT(now)))
}

// memberPositions 按平台岗位关联有效期取值。
func memberPositions(db *ent.Client, tenant uint32) *ent.MembershipPositionQuery {
	now := time.Now().UTC()
	return db.MembershipPosition.Query().Where(membershipposition.TenantID(tenant),
		membershipposition.DeletedAtIsNil(), membershipposition.StatusEQ(membershipposition.StatusActive),
		membershipposition.Or(membershipposition.StartAtIsNil(), membershipposition.StartAtLTE(now)),
		membershipposition.Or(membershipposition.EndAtIsNil(), membershipposition.EndAtGT(now)))
}
