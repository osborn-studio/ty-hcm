// 续办只重建原选择时的文件和路由，受理进度本身仍由登记锁内查证。
package directory

import (
	"slices"

	"go-wind-admin/app/admin/service/internal/perstore"
)

// remember 公开预检保留原状态，不将已收登记作为新单元下发。
func (p *ImportPlan) remember(v ImportChoice, u perstore.ImportGroup) {
	if p.resume == nil {
		p.resume = map[string]ImportChoice{}
	}
	v.Unit = u
	p.resume[v.Key] = v
}

// intent 前件和尝试随受理推进，原批、真实组键、内容、业务账套和物理行保持不变。
func (p ImportPlan) intent() []ImportChoice {
	groups := slices.Clone(p.Groups)
	for i, v := range groups {
		if original, ok := p.resume[v.Key]; ok {
			groups[i] = ImportChoice{Key: v.Key, State: "ELIGIBLE", Unit: original.Unit}
		}
	}
	return groups
}

// restore 仅把通过本次整组核权的回读组带回原状态，保留原尝试用于锁内防串单。
func (p ImportPlan) restore(groups []ImportChoice) []ImportChoice {
	for i, g := range groups {
		if old, ok := p.resume[g.Key]; ok && g.State == "SELECTED" {
			groups[i].State, groups[i].Original = old.State, old.Original
		}
	}
	return groups
}

// snapshotGroups 已核实未采用后，改错重报的原行前件也会随受理推进而变化。
// 仅对摘要副本剔除进度，实际登记仍使用当前查证的原尝试和原行。
func (p ImportPlan) snapshotGroups() []ImportChoice {
	groups := p.intent()
	for i, g := range groups {
		if !g.Unit.Hire || g.State != "ELIGIBLE" || g.Unit.Prior == "" {
			continue
		}
		g.Original, g.Unit.Prior = "", ""
		g.Unit.Lines = slices.Clone(g.Unit.Lines)
		for j := range g.Unit.Lines {
			g.Unit.Lines[j].Prior = 0
		}
		groups[i] = g
	}
	return groups
}
