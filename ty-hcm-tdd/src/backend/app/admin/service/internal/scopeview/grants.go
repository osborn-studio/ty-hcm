// 核对每个事项的当前业务修订、平台权限目录与企业角色投影。
package scopeview

import (
	"time"

	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmgrant"
	"go-wind-admin/app/admin/service/internal/data/ent/rolepermission"
	"go-wind-admin/app/admin/service/internal/roles"
	"go-wind-admin/app/admin/service/internal/scopecatalog"
	"go-wind-admin/app/admin/service/internal/scopeitem"
	"go-wind-admin/app/admin/service/internal/scopelimit"
)

// grants 仅读取当前授权，不以未来修订代替未配置的上限。
func (b *batch) grants() (map[string]*ent.HcmGrant, error) {
	rows, err := b.db.HcmGrant.Query().Where(hcmgrant.TenantID(b.TenantID), hcmgrant.BookID(b.BookID),
		hcmgrant.RoleIDIn(b.ids...), hcmgrant.RuleKeyHasPrefix("scope:"), hcmgrant.ValidFromLTE(b.At),
		hcmgrant.ValidUntilGT(b.At), hcmgrant.Or(hcmgrant.RevokedAtIsNil(), hcmgrant.RevokedAtGT(b.At))).All(b.ctx)
	if err != nil {
		return nil, err
	}
	// 每个规则编号必须同时对应本角色和完整事项。
	out := make(map[string]*ent.HcmGrant, len(rows))
	for _, g := range rows {
		if g.RuleKey != scopelimit.Rule(g.RoleID, g.ResourceCode, g.ActionCode) || out[g.RuleKey] != nil {
			return nil, roles.ErrConflict
		}
		out[g.RuleKey] = g
	}
	return out, nil
}

// projected 企业投影只接受同一角色尚未移除的明确允许。
func (b *batch) projected() (map[int64]map[int64]bool, error) {
	rows, err := b.db.RolePermission.Query().Where(rolepermission.TenantID(uint32(b.TenantID)), rolepermission.RoleIDIn(b.platformIDs...),
		rolepermission.EffectEQ(rolepermission.EffectAllow), rolepermission.DeletedAtIsNil(),
		rolepermission.StatusEQ(rolepermission.StatusOn), rolepermission.PermissionIDGT(0)).All(b.ctx)
	if err != nil {
		return nil, err
	}
	// 在内存中按平台角色与权限编号共同核对。
	out := make(map[int64]map[int64]bool, len(b.ids))
	for _, row := range rows {
		rid := int64(*row.RoleID)
		if out[rid] == nil {
			out[rid] = make(map[int64]bool)
		}
		out[rid][int64(*row.PermissionID)] = true
	}
	return out, nil
}

// links 一次读取所有核准事项，名称只用于匹配查询结果。
func (r *reader) links() (map[scopeitem.Item]scopeitem.Link, error) {
	list := make([]scopeitem.Item, 0, len(r.Catalog.Items))
	for _, item := range r.Catalog.Items {
		list = append(list, platform(item))
	}
	return scopeitem.Active(r.ctx, r.db, list)
}

// platform 转换受控目录中的业务事项。
func platform(it scopecatalog.Item) scopeitem.Item {
	return scopeitem.Item{Resource: it.Resource, Action: it.Action, Name: it.Name}
}

// items 先批量加载，再按核准目录的原始顺序生成管理页面。
func (b *batch) items() error {
	grants, err := b.grants()
	if err != nil {
		return err
	}
	links, err := b.links()
	if err != nil {
		return err
	}
	projected, err := b.projected()
	if err != nil {
		return err
	}
	return b.mergeItems(grants, links, projected)
}

// mergeItems 未配置的上限不推断任何有效范围。
func (b *batch) mergeItems(grants map[string]*ent.HcmGrant, links map[scopeitem.Item]scopeitem.Link, projected map[int64]map[int64]bool) error {
	for _, id := range b.ids {
		r := b.entries[id]
		r.limits = make(map[int64]map[scopelimit.Object]string)
		for _, item := range r.Catalog.Items {
			g := grants[scopelimit.Rule(id, item.Resource, item.Action)]
			if err := r.addItem(item, g, links[platform(item)], projected[id]); err != nil {
				return err
			}
		}
	}
	return nil
}

// addItem 授权已配置但关联失效时保留可核对的上限，禁止继续用于成员分配。
func (r *reader) addItem(it scopecatalog.Item, g *ent.HcmGrant, link scopeitem.Link, projected map[int64]bool) error {
	out := Item{ID: it.ID, Limit: []string{}, Selected: []string{}}
	if g != nil {
		out.GrantID, out.Until = g.ID, until(g.ValidUntil, g.RevokedAt)
		if g.Effect == "ALLOW" {
			if err := r.selectObjects(g, it, &out); err != nil {
				return err
			}
			out.Usable = scopelimit.MatchesProfile(g, it.Profile) && g.MenuEnabled && len(out.Limit) > 0 && link.PermissionID == g.PermissionID && link.MenuID == g.MenuID && projected[g.PermissionID]
		}
	}
	r.view.Items = append(r.view.Items, out)
	return nil
}

// selectObjects 匹配动作自身的叶级对象、工资组和核准版本。
func (r *reader) selectObjects(g *ent.HcmGrant, it scopecatalog.Item, out *Item) error {
	ceiling, err := scopelimit.Decode(g)
	if err != nil {
		return err
	}
	prior := make(map[scopelimit.Object]bool, len(ceiling))
	for _, o := range ceiling {
		prior[o] = true
	}
	// 同一事项内预存完整条件供成员回读，其他事项不得借用。
	allowed := make(map[scopelimit.Object]string, len(ceiling))
	for _, v := range it.Objects {
		key := scopelimit.Object{Kind: v.Kind, Key: v.Key, Group: v.Group, Source: r.Catalog.Version}
		if prior[key] {
			out.Limit = append(out.Limit, v.ID)
			allowed[key] = v.ID
		}
	}
	r.limits[g.ID] = allowed
	return nil
}

// until 含起点不含终点，预约撤销只会缩短有效期。
func until(end time.Time, revoked *time.Time) time.Time {
	if revoked != nil && revoked.Before(end) {
		return *revoked
	}
	return end
}
