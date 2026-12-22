// 按全部组织变化边界核对在职和预约任职。正式变更在生效事务中调用。
package per

import (
	"slices"

	"go-wind-admin/app/admin/service/internal/orgfacts"
	"go-wind-admin/app/admin/service/internal/orgperiod"
)

// OrgPlan 同企业核准全树，禁止把登录者可见的分支当作集团全树。
type OrgPlan struct {
	Zone   string           // 企业时区
	Tenant uint32           // 所属企业
	Root   uint32           // 集团根编号
	Nodes  []orgperiod.Node // 含当前和未来的组织版本
}

// boundaries 收集父链和任职组织的所有变化日。
func (p OrgPlan) boundaries() []orgfacts.Period {
	bounds := make([]orgfacts.Period, 0, len(p.Nodes))
	for _, n := range p.Nodes {
		bounds = append(bounds, orgfacts.Period{From: n.From, Until: n.Until})
	}
	return bounds
}

// orgView 同一生效日的组织版本仅还原一次。
type orgView struct {
	plan OrgPlan                              // 全部核准组织
	days map[string]map[uint32]orgperiod.Node // 请求内按日缓存
}

// at 从既有组织引擎取真实历史归属，停用和不存在都不可使用。
func (v orgView) at(day string, id uint32) (map[uint32]orgperiod.Node, error) {
	view, ok := v.days[day]
	if !ok {
		var err error
		view, err = orgperiod.At(v.plan.Nodes, v.plan.Root, day)
		if err != nil {
			return nil, orgfacts.ErrConflict
		}
		// 后续任职复用同一核准版本。
		v.days[day] = view
	}
	if view[id].Status != "ON" {
		return nil, orgfacts.ErrConflict
	}
	return view, nil
}

// CheckOrgChange 名称变化可保留，改变父链、类型、品牌或停用时须先办妥受影响的任职。
func CheckOrgChange(before, after OrgPlan, rows []orgfacts.Assignment) error {
	if before.Tenant == 0 || before.Tenant != after.Tenant || before.Root != after.Root {
		return orgfacts.ErrInvalid
	}
	if orgperiod.Validate(after.Nodes, after.Root) != nil {
		return orgfacts.ErrConflict
	}
	// 以新旧两棵树全部变更日的并集切分。
	left, right := before.view(), after.view()
	bounds := append(before.boundaries(), after.boundaries()...)
	for _, a := range rows {
		if err := left.compare(right, a, bounds); err != nil {
			return err
		}
	}
	return nil
}

// compare 从当前任职到已预约的全部变更日逐段反查。
func (left orgView) compare(right orgView, a orgfacts.Assignment, bounds []orgfacts.Period) error {
	if a.TenantID != left.plan.Tenant {
		return orgfacts.ErrForbidden
	}
	parts, err := timelineParts(a.Period, bounds)
	if err != nil {
		return err
	}
	// 任一后续期间出现冲突就不能通过。
	for _, p := range parts {
		if !samePath(left, right, a.OrgID, p.From) {
			return orgfacts.ErrConflict
		}
	}
	return nil
}

// view 每次办理独立快照，不能跨事务沿用。
func (p OrgPlan) view() orgView {
	return orgView{p, make(map[string]map[uint32]orgperiod.Node)}
}

// samePath 同一稳定编号在每层都必须继续归属同一经营上下文。
func samePath(left, right orgView, id uint32, day string) bool {
	a, err := left.at(day, id)
	b, other := right.at(day, id)
	if err != nil || other != nil {
		return false
	}
	// 比对真实历史路径，不能只按末级节点判断。
	x, ex := orgperiod.Path(a, id)
	y, ey := orgperiod.Path(b, id)
	if ex != nil || ey != nil || !slices.Equal(x, y) {
		return false
	}
	for _, key := range x {
		if a[key].Kind != b[key].Kind || a[key].Brand != b[key].Brand {
			return false
		}
	}
	return true
}
