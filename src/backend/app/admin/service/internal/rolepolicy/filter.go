// 拒绝条件独立保留。复制只提取已核准且不受角色明确拒绝的允许项。
package rolepolicy

import (
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/roles"
	"go-wind-admin/app/admin/service/internal/scopecatalog"
	"go-wind-admin/app/admin/service/internal/scopelimit"
)

// objectKey 不同账套或动作的拒绝互不影响。
type objectKey struct {
	book     int64  // 账套
	resource string // 资源
	action   string // 动作
	kind     string // 对象类型
	key      string // 对象稳定键
}

// denials 同一门店的整店允许不能绕过工资组限制。
type denials map[objectKey]map[string]bool

// add 明确拒绝和预约拒绝均不可通过复制角色绕过。
func (d denials) add(g *ent.HcmGrant) error {
	objects, err := scopelimit.Decode(g)
	if err != nil || len(objects) == 0 {
		return roles.ErrConflict
	}
	for _, o := range objects {
		k := objectKey{g.BookID, g.ResourceCode, g.ActionCode, o.Kind, o.Key}
		if d[k] == nil {
			d[k] = map[string]bool{}
		}
		d[k][o.Group] = true
	}
	return nil
}

// blocked 无工资组时适用覆盖该对象的全部拒绝。
func (d denials) blocked(g *ent.HcmGrant, o scopelimit.Object) bool {
	groups := d[objectKey{g.BookID, g.ResourceCode, g.ActionCode, o.Kind, o.Key}]
	return groups[""] || groups[o.Group] || o.Group == "" && len(groups) > 0
}

// supported 不把受字段、流程或状态限制的存量授权写成无限制允许。
func (s *snapshot) supported(c *choice, g *ent.HcmGrant) bool {
	if g.ValidFrom.After(s.At) || g.Effect != "ALLOW" {
		return false
	}
	if c.item.Resource != g.ResourceCode || c.item.Action != g.ActionCode || g.PermissionID != c.link.PermissionID || g.MenuID != c.link.MenuID {
		return false
	}
	// 必须完整匹配已核准的字段用途、状态、流程和节点。
	return scopelimit.MatchesProfile(g, c.item.Profile)
}

// object 固定完整叶级条件，不接受客户端覆盖工资组或版本。
func (c *choice) object(o scopecatalog.Object) scopelimit.Object {
	return scopelimit.Object{Kind: o.Kind, Key: o.Key, Group: o.Group, Source: c.source}
}

// visible 部分失去转授权的事项可以复制有效交集，禁止通过编辑覆盖隐藏的原范围。
func (s *snapshot) visible(c *choice, g *ent.HcmGrant, raw []scopelimit.Object, blocked denials) bool {
	if len(raw) == 0 {
		return !g.MenuEnabled
	}
	if !g.MenuEnabled || !s.projection[g.PermissionID] {
		return false
	}
	// 复制子集和当前整体分开处理。
	rule := c.rule(g)
	current, copyable := c.filter(g, raw, blocked)
	if len(copyable) > 0 && s.profile.State == "ENABLED" {
		copyRule := rule
		copyRule.ObjectIDs = copyable
		s.view.Copyable = append(s.view.Copyable, copyRule)
	}
	// 不允许把授权不完整的旧项当成本次可覆盖的范围。
	if len(current) != len(raw) {
		return false
	}
	rule.ObjectIDs = current
	c.current = rule
	s.view.Current = append(s.view.Current, rule)
	return true
}

// rule 预约撤销不可转为更长的原始截止时间。
func (c *choice) rule(g *ent.HcmGrant) Rule {
	out := Rule{BookID: g.BookID, SourceVersion: c.source, ItemID: c.item.ID, Until: g.ValidUntil.UTC()}
	if g.RevokedAt != nil && g.RevokedAt.Before(out.Until) {
		out.Until = g.RevokedAt.UTC()
	}
	return out
}

// filter 按核准目录次序计算上限交集，拒绝不作为源角色的业务允许带出。
func (c *choice) filter(g *ent.HcmGrant, raw []scopelimit.Object, blocked denials) ([]string, []string) {
	approved := map[scopelimit.Object]bool{}
	for _, o := range raw {
		approved[o] = true
	}
	var current, copyable []string
	// 按目录取有效对象，不从其他事项借用条件。
	for _, o := range c.item.Objects {
		v := c.object(o)
		if !approved[v] {
			continue
		}
		current = append(current, o.ID)
		if !blocked.blocked(g, v) {
			copyable = append(copyable, o.ID)
		}
	}
	return current, copyable
}
