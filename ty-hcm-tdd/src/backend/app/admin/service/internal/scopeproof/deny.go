// 同一账套下，任何有效角色显式拒绝的范围都不能从另一角色补回。
package scopeproof

import (
	"errors"

	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/scopelimit"
)

// denyKey 不依赖目录展示文本或角色，按原子动作和对象匹配。
type denyKey struct {
	resource string // 业务资源
	action   string // 单项操作
	kind     string // 对象类别
	key      string // 叶级范围
}

// blocked 保存对象被拒绝的工资组集合，空字符串表示整个对象。
type blocked map[denyKey]map[string]bool

// denials 只接收有效分配涉及的授权修订，即便关闭了菜单仍按拒绝范围拦截。
func denials(grants []*ent.HcmGrant) (blocked, error) {
	out := make(blocked)
	// 拒绝无需成员再次选择，也不从其他角色借用条件。
	for _, g := range grants {
		if g.Effect != "DENY" {
			continue
		}
		if err := out.add(g); err != nil {
			return nil, err
		}
	}
	return out, nil
}

// add 按稳定范围保留每条拒绝条件，拒绝损坏时停止回读。
func (out blocked) add(g *ent.HcmGrant) error {
	limits, err := scopelimit.Decode(g)
	if err != nil {
		return err
	}
	// 不明确的拒绝范围不能解释成没有拒绝。
	if len(limits) == 0 {
		return errors.New("拒绝规则缺少范围")
	}
	for _, o := range limits {
		if o.Kind == "" || o.Key == "" {
			return errors.New("拒绝对象缺少稳定标识")
		}
		// 同一对象可有多个独立的工资组拒绝条件。
		k := denyKey{g.ResourceCode, g.ActionCode, o.Kind, o.Key}
		if out[k] == nil {
			out[k] = make(map[string]bool)
		}
		out[k][o.Group] = true
	}
	return nil
}

// matches 未指定工资组的整店允许不能掩盖其中部分工资组的拒绝。
func (b blocked) matches(g *ent.HcmGrant, v scopelimit.Object) bool {
	groups := b[denyKey{g.ResourceCode, g.ActionCode, v.Kind, v.Key}]
	return groups[""] || groups[v.Group] || v.Group == "" && len(groups) > 0
}
