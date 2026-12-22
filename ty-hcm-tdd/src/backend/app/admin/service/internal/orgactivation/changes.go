// 原树仅改本次生效节点，受影响下级仅同步路径和审计身份。
package orgactivation

import (
	entgo "github.com/tx7do/go-crud/entgo"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/orgunit"
	"go-wind-admin/app/admin/service/internal/orgperiod"
)

// change 持有本次投影的真实版本、核准来源和 Holo 路径。
type change struct {
	node   orgperiod.Node     // 当日本节点版本
	source *ent.HcmOrgVersion // 本节点或最近到期上级的核准记录
	path   string             // 以最新父链重算的路径
}

// changes 一次读取企业原节点，避免对每层上级逐一查库。
func (b *batch) changes() ([]change, error) {
	units, err := b.tx.OrgUnit.Query().Where(orgunit.TenantID(b.TenantID), orgunit.DeletedAtIsNil()).
		Select(orgunit.FieldID, orgunit.FieldPath).Order(ent.Asc(orgunit.FieldID)).All(b.ctx)
	if err != nil {
		return nil, err
	}
	return b.planUnits(units)
}

// planUnits 忽略尚未生效的预留节点，真实缺失的稳定编号不能跳过。
func (b *batch) planUnits(units []*ent.OrgUnit) ([]change, error) {
	var list []change
	current := 0
	for _, unit := range units {
		if _, ok := b.view[unit.ID]; !ok {
			continue
		}
		current++
		// 对照原路径，只为直接核准节点及受影响下级建立写入计划。
		next, err := b.plan(unit)
		if err != nil {
			return nil, err
		}
		if next.source != nil {
			list = append(list, next)
		}
	}
	// 已生效的稳定编号必须全部仍在原目录。
	if current != len(b.view) {
		return nil, ErrConflict
	}
	return list, nil
}

// plan 使用 Holo 原路径算法按根至叶顺序处理，同日父子同时改隶按最后核准视图计算。
func (b *batch) plan(unit *ent.OrgUnit) (change, error) {
	chain, err := orgperiod.Path(b.view, unit.ID)
	if err != nil {
		return change{}, ErrConflict
	}
	item := change{node: b.view[unit.ID]}
	for _, id := range chain {
		item.path = entgo.ComputeTreePath(item.path, id)
		// 最近的到期祖先为路径变更提供来源，直接变更优先。
		if src := b.latest[id]; src != nil {
			item.source = src
		}
	}
	if len(item.path) > 512 {
		return change{}, ErrConflict
	}
	if b.latest[unit.ID] == nil && unit.Path != nil && *unit.Path == item.path {
		return change{}, nil
	}
	return item, nil
}
