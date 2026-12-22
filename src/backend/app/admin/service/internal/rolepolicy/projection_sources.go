// 每个处于开放状态的投影均须由原账套真实有效的业务权限上限支撑。
package rolepolicy

import (
	"maps"
	"slices"
	"strings"

	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmgrant"
	"go-wind-admin/app/admin/service/internal/roles"
	"go-wind-admin/app/admin/service/internal/scopeitem"
	"go-wind-admin/app/admin/service/internal/scopelimit"
)

// checkSources 先收齐每一账套的授权，再读取独立核准的可授目录。
func (v *projectionCheck) checkSources() error {
	rows, err := v.db.HcmGrant.Query().Where(hcmgrant.TenantID(int64(v.TenantID)), hcmgrant.RoleIDIn(v.profileIDs...),
		hcmgrant.PermissionIDIn(v.permissionIDs...), hcmgrant.MenuEnabled(true), hcmgrant.Effect("ALLOW"),
		hcmgrant.ValidUntilGT(v.At), hcmgrant.Or(hcmgrant.RevokedAtIsNil(), hcmgrant.RevokedAtGT(v.At))).All(v.ctx)
	if err != nil {
		return err
	}
	if err = v.sources(rows); err != nil {
		return err
	}
	// 一条企业级投影可能对应多本账套，任一来源缺少核准则整单拒绝。
	if err = v.authorize(); err != nil {
		return err
	}
	if len(v.books) != len(v.BookIDs) {
		return roles.ErrForbidden
	}
	return v.confirm()
}

// sources 投影跨角色共享权限编号时，只认逐对核对成功的原上限。
func (v *projectionCheck) sources(rows []*ent.HcmGrant) error {
	proven := map[pair]bool{}
	books := map[int64]bool{}
	for _, g := range rows {
		k := pair{g.RoleID, g.PermissionID}
		if v.pairs[k] == 0 {
			continue
		}
		// 管理规则、伪造前缀和预约生效均不能证明当前可转授。
		if g.ValidFrom.After(v.At) || g.RuleKey != scopelimit.Rule(g.RoleID, g.ResourceCode, g.ActionCode) {
			return roles.ErrForbidden
		}
		proven[k] = true
		books[g.BookID] = true
		v.grants = append(v.grants, g)
	}
	if len(proven) != len(v.pairs) {
		return roles.ErrForbidden
	}
	// 账套顺序由共用的核准入口统一处理。
	v.BookIDs = slices.Collect(maps.Keys(books))
	return nil
}

// sourceKey 资源及动作必须在同一核准账套内，禁止借用其他动作的范围。
type sourceKey struct {
	book     int64  // 核准来源
	resource string // 资源编码
	action   string // 动作编码
}

// indexSources 按核准账套、资源和动作索引完整事项。
func (v *projectionCheck) indexSources() (map[sourceKey]*choice, []scopeitem.Item) {
	choices := map[sourceKey]*choice{}
	var items []scopeitem.Item
	for i, c := range v.catalogs {
		for _, it := range c.Items {
			// 平台管理职责绝不通过业务目录转授。
			if strings.EqualFold(it.Resource, "hcm.platform") {
				continue
			}
			choices[sourceKey{v.books[i], it.Resource, it.Action}] = &choice{item: it, source: c.Version}
			items = append(items, platform(it))
		}
	}
	return choices, items
}

// confirm 只读现有的业务权限与菜单关联，不补建目录。
func (v *projectionCheck) confirm() error {
	choices, items := v.indexSources()
	// 校验平台目录只调用只读入口，缺失和歧义均不得自动重建。
	links, err := scopeitem.Active(v.ctx, v.db, items)
	if err != nil {
		return err
	}
	for _, g := range v.grants {
		c := choices[sourceKey{g.BookID, g.ResourceCode, g.ActionCode}]
		if !v.exact(g, c, links) {
			return roles.ErrForbidden
		}
	}
	return nil
}

// exact 全部叶级条件和当前目录版本必须一致，不以部分交集代表原始授权。
func (v *projectionCheck) exact(g *ent.HcmGrant, c *choice, links map[scopeitem.Item]scopeitem.Link) bool {
	if c == nil {
		return false
	}
	link, ok := links[platform(c.item)]
	if !ok {
		return false
	}
	c.link = link
	// 复用业务模板对菜单、权限、用途、对象和工资组的完整核验。
	if !v.supported(c, g) {
		return false
	}
	objects, err := scopelimit.Decode(g)
	if err != nil || len(objects) == 0 {
		return false
	}
	current, _ := c.filter(g, objects, nil)
	return len(current) == len(objects)
}
