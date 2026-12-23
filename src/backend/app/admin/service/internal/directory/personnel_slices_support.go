// 借调片的切片边界同时取自父段所在门店的核算责任：父段换版落在支援中段时逐片核对，不因整片跨版误作无权；
// 父段对切出的片并非全部可见时不并入其边界，不以子段的拆分行暴露无权父段的换版时间。
package directory

import (
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/orgfacts"
	"go-wind-admin/app/admin/service/internal/perroll"
)

// supportBounds 借调父段所在门店的历史主核算和当前账套汇总责任的起止日同样是切片边界，使每一片都落在
// 父段的同一核算版本内逐片核对；非借调或父段记录缺失时不增加边界，缺版仍由 checkParent 报告。
// 边界只在父段对切出的每一片都可见时才并入，任一片见不到父段时子段保持整片。
func (d *payrollData) supportBounds(bounds []perroll.Window, s *payrollSubject) []perroll.Window {
	if s.segment.Kind != "SECONDMENT" || s.segment.ParentID == nil {
		return bounds
	}
	parent := d.parents[*s.segment.ParentID]
	// 父段记录缺失按缺版报告，无需再按其门店切片。
	if parent == nil {
		return bounds
	}
	// 与 attributed 共用门店核算范围缓存，展开次数不随切片数增长。
	proposed := d.account(uint32(parent.OrgID), s.span.From).append(bounds)
	// 任一片见不到父段时不并入其门店边界，改由 checkParent 对整片核对。
	if d.supportHidden(parent, s.span, proposed) {
		return bounds
	}
	return proposed
}

// supportHidden 按拟加边界切开支援片，沿用逐片核对父段的同一门店授权和账套范围，判断是否至少有一片见不到父段；
// 拟加边界非法时不在切片阶段判断，照旧并入后由逐片入口报告来源期间非法。
func (d *payrollData) supportHidden(parent *ent.HcmPerSegment, span orgfacts.Period, proposed []perroll.Window) bool {
	parts, err := perroll.Parts(d.batch.request.Month, payrollPartWindow(span), proposed)
	if err != nil {
		return false
	}
	for _, part := range parts {
		// 循环只在内存中逐片核对已批量加载的父段，不含查询。
		if !d.permitted(parent, payrollPeriod(part)) || !d.accounted(parent, payrollPeriod(part)) {
			return true
		}
	}
	return false
}
