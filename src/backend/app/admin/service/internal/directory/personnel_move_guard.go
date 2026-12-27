// 异动纯判定仅消费锁内重读的原单、当前授权和冲突检查，不通过请求传递核验结果。
package directory

import (
	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/app/admin/service/internal/roles"
)

// MoveRef 原单与批准修订唯一定位生效范围，跨公司才包含接收公司。
type MoveRef struct {
	Tenant, Job     int64  // 企业与原雇佣主键
	Case, Revision  int64  // 单号与批准修订
	Kind, Subject   string // 类别与归并后的自然人
	Company, Target string // 原公司、接收公司
	Segment, Day    string // 派出段号、核准生效日
}

// MoveImpact 给 0033 传递实际区间和工资差异，具体冲突表由统一实现判定。
type MoveImpact struct {
	MoveRef              // 锁内回查的原单
	PayDifference        // 从前后工资组推导
	CutsParent    bool   // 是否切断派出段
	Until         string // 受影响段的排他终点，空为开放
}

// MoveGuard 由执行或续办入口提供，不在判定中自行实现审批、授权、锁期和占位。
type MoveGuard struct {
	Ref                 MoveRef                // 原批准
	Today               string                 // 业务地当日
	Approved, Confirmed bool                   // 已批准且显式确认
	Current, Authorized bool                   // 原修订及全部范围仍有效
	Unlocked, Resume    bool                   // 所有改动日均未锁、是否续办
	Check               func(MoveImpact) error // 必须由 0033 全量核对同人事项
}

// moveKeys 核准键不再裁剪或隐式转换。
func moveKeys(values ...string) bool {
	for _, v := range values {
		if key, err := per.BusinessKey(v); err != nil || key != v {
			return false
		}
	}
	return true
}

// ready 期满、获批和确认互不代替，迟办不得用当前日期重写批准日。
func (g MoveGuard) ready() error {
	if !g.Authorized {
		return roles.ErrForbidden
	}
	if err := g.Ref.valid(); err != nil {
		return err
	}
	// 用自然日比较到期，锁期和事项按改写范围另查。
	if _, err := per.BusinessPeriod(g.Ref.Day, g.Today); err != nil || g.Today == "" {
		return roles.ErrConflict
	}
	if !g.Approved || !g.Confirmed || !g.Current || !g.Unlocked || g.Check == nil {
		return roles.ErrConflict
	}
	return nil
}

// valid 对照原单核实主体、公司、段和批准修订。
func (r MoveRef) valid() error {
	if r.Tenant <= 0 || r.Job <= 0 || r.Case <= 0 || r.Revision <= 0 || !moveKeys(r.Subject, r.Company, r.Segment) {
		return roles.ErrInvalid
	}
	// 只在跨公司时接收另一家公司。
	if r.Kind == "TRANSFER" {
		if !moveKeys(r.Target) || r.Target == r.Company {
			return roles.ErrInvalid
		}
	} else if r.Target != "" {
		return roles.ErrInvalid
	}
	return nil
}

// conflicts 只有状态和单独调薪不切主岗。
func (g MoveGuard) conflicts(diff PayDifference, until string) error {
	cut := g.Ref.Kind != "PAY" && g.Ref.Kind != "PROBATION"
	return g.Check(MoveImpact{MoveRef: g.Ref, PayDifference: diff, CutsParent: cut, Until: until})
}

// stage 区分首次确认与原批准的执行续办。
func (g MoveGuard) stage() string {
	if g.Resume {
		return "RESUME"
	}
	return "EXECUTE"
}
