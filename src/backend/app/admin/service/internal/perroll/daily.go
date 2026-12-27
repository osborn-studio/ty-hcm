// 复用组织的精确十进制计算，对分页前所有获权的当天任职段核量。
package perroll

import (
	"go-wind-admin/app/admin/service/internal/orgfacts"
	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/app/admin/service/internal/roles"
)

// DailyShares 只接受同一授权交集内的期量依据。
type DailyShares struct {
	Scope    orgfacts.Scope                 // 当前企业、账套和组织范围
	Segments map[string]orgfacts.Assignment // 按实际段批量读取
}

// Total 无量权时不展示，获权后缺依据或覆盖不完整则阻断。
func (d *DailyShares) Total(list per.DailyList) (string, error) {
	if d == nil || len(list.Active) == 0 {
		return "", nil
	}
	day, err := per.BusinessPeriod(list.Day, list.Day)
	if err != nil {
		return "", roles.ErrConflict
	}
	scope := d.Scope
	scope.Period = day
	// 每一份依据必须指向当前筛选中的同一雇佣和人员。
	return d.rollup(list, scope)
}

// rollup 不从代表工作或分页子集推算总量。
func (d *DailyShares) rollup(list per.DailyList, scope orgfacts.Scope) (string, error) {
	rows := make([]orgfacts.Assignment, 0, len(list.Active))
	for id, w := range list.Active {
		a := d.Segments[id]
		if a.Segment != id || a.Person != w.Root || a.Employment != w.Job || a.Kind != w.Kind {
			return "", roles.ErrConflict
		}
		rows = append(rows, a)
	}
	return dayQuantity(scope, rows)
}

// dayQuantity 份额、工资组和币种核验沿用已经批准的期间汇总。
func dayQuantity(scope orgfacts.Scope, rows []orgfacts.Assignment) (string, error) {
	summary, err := per.SecondmentSummary(scope, rows)
	if err != nil || summary.Segments != len(rows) || len(summary.Periods) != 1 {
		return "", roles.ErrConflict
	}
	return summary.Periods[0].Value, nil
}
