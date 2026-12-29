// 真实目录与角色授权交集，服务端配置仅提供核准叶级条件。
package scopeproof

import (
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmgrant"
	"go-wind-admin/app/admin/service/internal/data/ent/rolepermission"
	"go-wind-admin/app/admin/service/internal/scopecatalog"
	"go-wind-admin/app/admin/service/internal/scopeitem"
	"go-wind-admin/app/admin/service/internal/scopelimit"
)

// permission 保存单一角色及单一事项的允许范围。
type permission struct {
	grant   *ent.HcmGrant                             // 当前有效修订
	item    scopecatalog.Item                         // 已核准事项
	objects map[scopelimit.Object]scopecatalog.Object // 完整条件含关系版本
}

// action 资源加动作唯一确定一个业务事项。
type action struct {
	resource string // 业务资源
	code     string // 原子操作
}

// projection 角色与权限必须同时匹配，不能做两个独立集合。
type projection struct {
	role       int64 // 本企业角色
	permission int64 // 已核准权限点
}

// references 仅保存当前成员涉及的企业投影和公开业务目录。
type references struct {
	version string                            // 核准版本
	items   map[action]scopecatalog.Item      // 业务事项
	links   map[scopeitem.Item]scopeitem.Link // 有效菜单和权限
	roles   map[projection]bool               // 角色权限投影
}

// platform 目录标识只来自服务端核准记录。
func platform(item scopecatalog.Item) scopeitem.Item {
	return scopeitem.Item{Resource: item.Resource, Action: item.Action, Name: item.Name}
}

// directory 使用完整的权限点与菜单关联。
func (s *reader) directory(cat scopecatalog.Catalog) (references, error) {
	r, list := indexCatalog(cat)
	var err error
	r.links, err = scopeitem.Active(s.ctx, s.db, list)
	if err != nil {
		return references{}, err
	}
	r.roles, err = s.projection()
	return r, err
}

// projection 只加载已启用且未删除的角色权限关联。
func (s *reader) projection() (map[projection]bool, error) {
	if len(s.assignments) == 0 {
		return nil, nil
	}
	ids := make([]uint32, 0, len(s.assignments))
	for _, a := range s.assignments {
		ids = append(ids, uint32(a.RoleID))
	}
	rows, err := s.db.RolePermission.Query().Where(rolepermission.TenantID(s.k.TenantID), rolepermission.RoleIDIn(ids...),
		rolepermission.StatusEQ(rolepermission.StatusOn), rolepermission.PermissionIDGT(0), rolepermission.EffectEQ(rolepermission.EffectAllow), rolepermission.DeletedAtIsNil()).All(s.ctx)
	if err != nil {
		return nil, err
	}
	// 以角色和权限组成的有序对检测实际关联。
	links := make(map[projection]bool)
	for _, v := range rows {
		links[projection{int64(*v.RoleID), int64(*v.PermissionID)}] = true
	}
	return links, nil
}

// currentGrants 仅以本成员实际有效分配涉及的角色为候选。
func (s *reader) currentGrants(books ...int64) ([]*ent.HcmGrant, error) {
	if len(s.assignments) == 0 {
		return nil, nil
	}
	ids := make([]int64, 0, len(s.assignments))
	for _, a := range s.assignments {
		ids = append(ids, a.RoleID)
	}
	return s.db.HcmGrant.Query().Where(hcmgrant.TenantID(int64(s.k.TenantID)), hcmgrant.BookIDIn(books...),
		hcmgrant.RoleIDIn(ids...), hcmgrant.ValidFromLTE(s.k.At), hcmgrant.ValidUntilGT(s.k.At),
		hcmgrant.Or(hcmgrant.RevokedAtIsNil(), hcmgrant.RevokedAtGT(s.k.At))).All(s.ctx)
}

// permissions 将完整修订按主键索引，避免在读取成员行时逐项查库。
func (s *reader) permissions(cat scopecatalog.Catalog) (map[int64]permission, error) {
	r, err := s.directory(cat)
	if err != nil {
		return nil, err
	}
	grants, err := s.currentGrants(s.book.ID)
	if err != nil {
		return nil, err
	}
	// 合并全部当前角色的拒绝，避免在循环次序中改变判定。
	return s.combine(r, grants)
}

// filter 所有适用拒绝先于允许生效。
func (r references) filter(grants []*ent.HcmGrant, denies blocked) (map[int64]permission, error) {
	allowed := make(map[int64]permission)
	// 只有启用的该事项业务修订才可以追加成员范围。
	for _, g := range grants {
		item, ok := r.valid(g)
		if !ok {
			continue
		}
		objects, err := r.objects(item, g, denies)
		if err != nil {
			return nil, err
		}
		allowed[g.ID] = permission{g, item, objects}
	}
	return allowed, nil
}

// valid 排除管理预设与其他用途的授权。
func (r references) valid(g *ent.HcmGrant) (scopecatalog.Item, bool) {
	if !g.MenuEnabled || g.Effect != "ALLOW" || g.RuleKey != scopelimit.Rule(g.RoleID, g.ResourceCode, g.ActionCode) {
		return scopecatalog.Item{}, false
	}
	item, ok := r.items[action{g.ResourceCode, g.ActionCode}]
	if !ok || !scopelimit.MatchesProfile(g, item.Profile) || !r.roles[projection{g.RoleID, g.PermissionID}] {
		return scopecatalog.Item{}, false
	}
	// 菜单标识和权限标识必须来自同一个真实目录关系。
	link, ok := r.links[platform(item)]
	return item, ok && link.PermissionID == g.PermissionID && link.MenuID == g.MenuID
}

// objects 角色上限和 B0 目录逐条求交。新目录版本不自动继承旧选项。
func (r references) objects(item scopecatalog.Item, g *ent.HcmGrant, denies blocked) (map[scopelimit.Object]scopecatalog.Object, error) {
	limits, err := scopelimit.Decode(g)
	if err != nil {
		return nil, err
	}
	in := make(map[scopelimit.Object]bool)
	for _, v := range limits {
		if !denies.matches(g, v) {
			in[v] = true
		}
	}
	out := make(map[scopelimit.Object]scopecatalog.Object)
	// 目录已按业务规则展开至叶级，禁用临时扩大到下级的解释。
	for _, v := range item.Objects {
		key := scopelimit.Object{Kind: v.Kind, Key: v.Key, Group: v.Group, Source: r.version}
		if in[key] {
			out[key] = v
		}
	}
	return out, nil
}
