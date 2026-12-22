// 按账套和完整动作组合批量核对可授目录、角色上限和权限投影。
package rolepolicy

import (
	"strings"

	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmgrant"
	"go-wind-admin/app/admin/service/internal/data/ent/rolepermission"
	"go-wind-admin/app/admin/service/internal/roles"
	"go-wind-admin/app/admin/service/internal/scopecatalog"
	"go-wind-admin/app/admin/service/internal/scopeitem"
	"go-wind-admin/app/admin/service/internal/scopelimit"
)

// operation 按核准动作定位当前授权，同名目录不参与匹配。
type operation struct {
	book int64  // 核准账套
	key  string // 角色动作的稳定规则
}

// permissions 处理各账套共享的平台目录和独立的上限。
type permissions struct {
	links  map[scopeitem.Item]scopeitem.Link // 可用或待创建的业务目录
	rules  map[operation]*ent.HcmGrant       // 尚未结束的允许项
	denies denials                           // 复制时排除的显式拒绝
}

// platform 业务动作始终使用独立的权限命名空间。
func platform(it scopecatalog.Item) scopeitem.Item {
	return scopeitem.Item{Resource: it.Resource, Action: it.Action, Name: it.Name}
}

// load 目录缺失时返回空列表，原有授权不参与本次保存。
func (s *snapshot) load() error {
	if len(s.catalogs) == 0 {
		return nil
	}
	var items []scopeitem.Item
	// 跨账套目录项按资源和动作统一读取。
	for _, c := range s.catalogs {
		for _, it := range c.Items {
			items = append(items, platform(it))
		}
	}
	// 权限、菜单与关联预先加载。
	links, err := scopeitem.Candidates(s.ctx, s.tx.Client(), items)
	if err != nil {
		return err
	}
	p := permissions{links: links, rules: map[operation]*ent.HcmGrant{}, denies: denials{}}
	if err = s.readGrants(s.books, p); err != nil {
		return err
	}
	return s.describe(p)
}

// readGrants 只在可转授账套内加载业务授权和拒绝，管理职责不进入业务目录。
func (s *snapshot) readGrants(books []int64, p permissions) error {
	rows, err := s.tx.HcmGrant.Query().Where(hcmgrant.TenantID(int64(s.TenantID)), hcmgrant.RoleID(int64(s.RoleID)),
		hcmgrant.BookIDIn(books...), hcmgrant.Or(hcmgrant.RuleKeyHasPrefix("scope:"), hcmgrant.Effect("DENY")),
		hcmgrant.ValidUntilGT(s.At), hcmgrant.Or(hcmgrant.RevokedAtIsNil(), hcmgrant.RevokedAtGT(s.At))).
		Order(ent.Asc(hcmgrant.FieldID)).All(s.ctx)
	if err != nil {
		return err
	}
	// 物理修订变化必须使待确认预览失效。
	s.grants = rows
	for _, g := range rows {
		if err = p.add(g); err != nil {
			return err
		}
	}
	return s.projected()
}

// add 预约修订和用途不明的上限不能被当前模板接管。
func (p permissions) add(g *ent.HcmGrant) error {
	if g.Effect == "DENY" {
		if err := p.denies.add(g); err != nil {
			return err
		}
		if !strings.HasPrefix(g.RuleKey, "scope:") {
			return nil
		}
	}
	k := operation{g.BookID, g.RuleKey}
	if p.rules[k] != nil {
		return roles.ErrConflict
	}
	p.rules[k] = g
	return nil
}

// projected 已撤下的企业投影不能作为有效上限复制。
func (s *snapshot) projected() error {
	rows, err := s.tx.RolePermission.Query().Where(rolepermission.TenantID(s.TenantID), rolepermission.RoleID(s.RoleID),
		rolepermission.PermissionIDGT(0)).All(s.ctx)
	if err != nil {
		return err
	}
	s.projection = map[int64]bool{}
	s.blocked = map[int64]bool{}
	for _, r := range rows {
		// 软删除、重复和显式拒绝不允许恢复。
		id := int64(*r.PermissionID)
		if _, ok := s.projection[id]; ok || r.DeletedAt != nil || r.Effect == nil || *r.Effect != rolepermission.EffectAllow {
			s.projection[id] = false
			s.blocked[id] = true
			continue
		}
		s.projection[id] = r.Status != nil && *r.Status == rolepermission.StatusOn
	}
	return nil
}

// describe 输出顺序按账套编号和目录原序固定。
func (s *snapshot) describe(p permissions) error {
	for i, c := range s.catalogs {
		out := Catalog{BookID: s.books[i], SourceVersion: c.Version}
		for _, it := range c.Items {
			// 逐项核对预载的目录与权限。
			if err := s.offer(&out, it, p); err != nil {
				return err
			}
		}
		if len(out.Items) > 0 {
			s.view.Catalogs = append(s.view.Catalogs, out)
		}
	}
	return nil
}

// offer 独立保留管理职责，不将其当作企业业务事项。
func (s *snapshot) offer(out *Catalog, it scopecatalog.Item, p permissions) error {
	link, ok := p.links[platform(it)]
	if !ok || s.blocked[link.PermissionID] || strings.EqualFold(it.Resource, "hcm.platform") || len(it.Objects) == 0 {
		return nil
	}
	k := subject{out.BookID, it.ID}
	candidate := &choice{source: out.SourceVersion, item: it, link: link}
	if err := s.include(k, candidate, p); err != nil {
		return err
	}
	// 只允许完整核准的事项被后续写入。
	if s.choices[k] != nil {
		out.Items = append(out.Items, it)
	}
	return nil
}

// include 未启用、已失联或附加特殊限制的旧项保持原状。
func (s *snapshot) include(k subject, c *choice, p permissions) error {
	key := scopelimit.Rule(int64(s.RoleID), c.item.Resource, c.item.Action)
	g := p.rules[operation{k.book, key}]
	if g != nil {
		if !s.supported(c, g) {
			return nil
		}
		// 只复制当前有效并核准的完整对象。
		raw, err := scopelimit.Decode(g)
		if err != nil {
			return err
		}
		if !s.visible(c, g, raw, p.denies) {
			return nil
		}
	}
	s.choices[k] = c
	s.order = append(s.order, k)
	return nil
}
