// 分账套的企业里，没有管理资格的人只看得到本人和获准组织里的人。用户列表、筛选、候选、角色成员、维护和激活共用这一份范围。
package directory

import (
	"context"
	"maps"
	"slices"

	api "go-wind-admin/api/gen/go/identity/service/v1"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperdocket"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperentryaccess"
	"go-wind-admin/app/admin/service/internal/data/ent/position"
	"go-wind-admin/app/admin/service/internal/data/ent/user"
	"go-wind-admin/app/admin/service/internal/identity"
)

// userScope 一名登录人能看到的用户范围，只用于没有管理资格的人。
type userScope struct {
	actor identity.Actor  // 已核准的登录人
	tree  *orgTree        // 企业当前组织
	orgs  map[uint32]bool // 本人获准的组织
}

// scopeUsers 有管理资格或不分账套时返回空值，表示不按本人裁剪。
func (v directoryView) scopeUsers(ctx context.Context, db *ent.Client, a identity.Actor) (*userScope, error) {
	v, err := v.narrow(ctx, db, a)
	if err != nil || v.own == nil {
		return nil, err
	}
	tr, err := orgLoad(ctx, db, a.TenantID)
	if err != nil {
		return nil, err
	}
	return &userScope{actor: a, tree: tr, orgs: v.sees(tr)}, nil
}

// SeesUser 当前登录人能不能看到这个账号。看不到和不存在由调用方给出相同答复。
func SeesUser(ctx context.Context, db *ent.Client, a identity.Actor, id uint32) (bool, error) {
	v, _, err := resolveView(ctx, db, a)
	if err != nil {
		return false, err
	}
	s, err := v.scopeUsers(ctx, db, a)
	if err != nil || s == nil {
		return s == nil && err == nil, err
	}
	return s.sees(ctx, db, id)
}

// sees 判断一个账号在不在范围里。
func (s *userScope) sees(ctx context.Context, db *ent.Client, id uint32) (bool, error) {
	ids, err := s.people(ctx, db)
	return err == nil && slices.Contains(ids, id), err
}

// people 本人、归属在获准组织里的人，以及正在这些组织办入职的人。
func (s *userScope) people(ctx context.Context, db *ent.Client) ([]uint32, error) {
	orgs := slices.Collect(maps.Keys(s.orgs))
	ids, err := orgUsers(ctx, db, s.actor.TenantID, orgs)
	if err != nil {
		return nil, err
	}
	joining, err := s.joining(ctx, db, orgs)
	return append(append(ids, joining...), s.actor.UserID), err
}

// joining 入职专用账号还没有组织归属，按入职单的门店判断，当面激活前才能按登录名查到。
func (s *userScope) joining(ctx context.Context, db *ent.Client, orgs []uint32) ([]uint32, error) {
	rows, err := db.HcmPerEntryAccess.Query().Where(hcmperentryaccess.TenantID(int64(s.actor.TenantID)), hcmperentryaccess.BookID(s.actor.BookID),
		hcmperentryaccess.Dedicated(true), hcmperentryaccess.StateIn("PENDING", "WRITABLE", "READ_ONLY")).All(ctx)
	if err != nil || len(rows) == 0 {
		return nil, err
	}
	people := map[int64]uint32{}
	for _, r := range rows {
		people[r.CaseID] = uint32(r.UserID)
	}
	// 再用入职单的门店筛一次。
	cases, err := s.entryCases(ctx, db, slices.Collect(maps.Keys(people)), orgs)
	ids := make([]uint32, 0, len(cases))
	for _, id := range cases {
		ids = append(ids, people[id])
	}
	return ids, err
}

// entryCases 一次取回落在获准组织里的入职单，不逐人查询。
func (s *userScope) entryCases(ctx context.Context, db *ent.Client, cases []int64, orgs []uint32) ([]int64, error) {
	shops := make([]int64, 0, len(orgs))
	for _, id := range orgs {
		shops = append(shops, int64(id))
	}
	var found []int64
	err := db.HcmPerDocket.Query().Where(hcmperdocket.TenantID(int64(s.actor.TenantID)), hcmperdocket.BookID(s.actor.BookID),
		hcmperdocket.CaseIDIn(cases...), hcmperdocket.OrgIDIn(shops...)).Select(hcmperdocket.FieldCaseID).Scan(ctx, &found)
	return found, err
}

// list 总数、筛选和候选都从同一份范围里取。关键词只对登录名和姓名，不能用号码或邮箱试出人。
func (s *userScope) list(ctx context.Context, db *ent.Client, q *api.DirectoryQuery) (*api.DirectoryList, error) {
	ids, err := s.chosen(ctx, db, q.OrgUnitId)
	if err != nil {
		return nil, err
	}
	search := userSearch{tenant: s.actor.TenantID, query: q}
	out, err := search.page(ctx, db, search.start(db).Where(user.IDIn(ids...)))
	if err != nil {
		return nil, err
	}
	s.hideContacts(out.Items)
	return out, nil
}

// chosen 没有选组织时是全部看得到的人，选了组织时只算这个分支里获准的部分。看不到的组织按不存在处理。
func (s *userScope) chosen(ctx context.Context, db *ent.Client, root uint32) ([]uint32, error) {
	if root == 0 {
		return s.people(ctx, db)
	}
	if !s.orgs[root] {
		return nil, ErrNotFound
	}
	nodes, err := s.tree.branch(root)
	if err != nil {
		return nil, err
	}
	branch := slices.DeleteFunc(orgIDs(nodes), func(id uint32) bool { return !s.orgs[id] })
	return orgUsers(ctx, db, s.actor.TenantID, branch)
}

// hideContacts 手机和邮箱只留本人的，别人的不填任何内容，应答里也不出现这两项。
func (s *userScope) hideContacts(rows []*api.DirectoryItem) {
	for _, r := range rows {
		if r.Id != s.actor.UserID {
			r.Phone, r.Email = "", ""
		}
	}
}

// trimMembers 角色成员只列看得到的人，和用户列表保持一致。
func (s *userScope) trimMembers(ctx context.Context, db *ent.Client, out *api.DirectoryList) error {
	ids, err := s.people(ctx, db)
	if err != nil {
		return err
	}
	for _, r := range out.Items {
		r.MemberIds = slices.DeleteFunc(r.MemberIds, func(id uint32) bool { return !slices.Contains(ids, id) })
	}
	return nil
}

// guardUser 在核对版本以前判断要改的人看不看得到，答复不透露账号是否存在。别人的联系方式看不到，也就不能改。
func (c *command) guardUser(ctx context.Context, db *ent.Client, s *userScope) error {
	c.op.Orgs = s.orgs
	if c.op.ID == 0 {
		// 不归到任何组织的新用户，建完以后自己也看不到。
		if len(c.op.Data.OrgUnitIds) == 0 {
			return ErrInvalid
		}
		return nil
	}
	ok, err := s.sees(ctx, db, c.op.ID)
	if err != nil {
		return err
	}
	if !ok {
		return ErrNotFound
	}
	if c.op.ID != s.actor.UserID && (c.op.Has("phone") || c.op.Has("email")) {
		return ErrForbidden
	}
	return nil
}

// checkScope 归属只能在获准组织里增减。页面带回来的其他归属必须原样保留，不能顺带去掉。
func (e *userEdit) checkScope(ctx context.Context, db *ent.Client, orgs, positions []uint32) error {
	if e.Orgs == nil {
		return nil
	}
	for _, id := range changedIDs(e.current.OrgUnitIds, orgs) {
		if !e.Orgs[id] {
			return ErrForbidden
		}
	}
	moved := e.movedPositions(positions)
	if len(moved) == 0 {
		return nil
	}
	// 增减的岗位都要属于获准组织，一次查询核对全部。
	count, err := db.Position.Query().Where(position.TenantID(e.TenantID), position.IDIn(moved...),
		position.OrgUnitIDIn(slices.Collect(maps.Keys(e.Orgs))...)).Count(ctx)
	if err == nil && count != len(moved) {
		return ErrForbidden
	}
	return err
}

// movedPositions 增减的岗位，加上换主岗时涉及的新旧两个岗位。只剩一个岗位时主岗由系统自动落上去，不算本人改动。
func (e *userEdit) movedPositions(positions []uint32) []uint32 {
	moved := changedIDs(e.current.PositionIds, positions)
	if e.primary != e.current.PrimaryPositionId {
		moved = append(moved, e.current.PrimaryPositionId)
		if len(positions) > 1 {
			moved = append(moved, e.primary)
		}
	}
	slices.Sort(moved)
	return slices.DeleteFunc(slices.Compact(moved), func(id uint32) bool { return id == 0 })
}

// changedIDs 两组编号之间新增和去掉的部分。
func changedIDs(before, after []uint32) []uint32 {
	return append(omittedIDs(after, before), omittedIDs(before, after)...)
}
