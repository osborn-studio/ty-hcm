// 任职预检由全量可信资料构建，结果只在核权后供受理与生效复核。
package per

import (
	"fmt"

	"go-wind-admin/app/admin/service/internal/orgfacts"
)

// CoveragePlan 由同一快照的核准事实组成。调用方不能以查看权限过滤输入。
type CoveragePlan struct {
	Terms    []EmploymentWindow // 当前及拟生效雇佣
	Segments []SegmentBasis     // 有效修订对应的所有段
	Org      OrgPlan            // 企业组织全树
	Business string             // 核算业务
	Books    []BookLink         // 账套时刻映射
	Duties   []orgfacts.Rule    // 全部责任依据
}

// SegmentBasis 仅使用当前段实际引用的核准资料。
type SegmentBasis struct {
	Assignment orgfacts.Assignment  // 完整任职
	References []orgfacts.Reference // 岗位、占用及工资组
	Calendars  []CalendarBasis      // 工作地对应日历
	Source     string               // 核准来源编号
	Object     string               // 核准分摊对象
	Costs      []orgfacts.Cost      // 该对象的分摊
}

// CheckEntry 由事务服务批量复核整份办理范围，返回前撤权则连缺口详情一起收回。
func (p CoveragePlan) CheckEntry(authorized func([]orgfacts.Assignment) bool) error {
	if authorized == nil || !authorized(p.assignments()) {
		return orgfacts.ErrForbidden
	}
	err := p.Check()
	if !authorized(p.assignments()) {
		return orgfacts.ErrForbidden
	}
	return err
}

// assignments 每次重建任职副本，核权方不能改变计算范围。
func (p CoveragePlan) assignments() []orgfacts.Assignment {
	rows := make([]orgfacts.Assignment, 0, len(p.Segments))
	for _, s := range p.Segments {
		rows = append(rows, s.Assignment)
	}
	return rows
}

// Check 仅供内部复核，不携带其他账套人员及记录标识。
func (p CoveragePlan) Check() error {
	rows := p.assignments()
	if err := CheckEmploymentTimeline(p.Terms, rows); err != nil {
		return fmt.Errorf("雇佣任职期间 %w", err)
	}
	// 按同一来源和组织树逐段核对，任一失败即阻断。
	for _, s := range p.Segments {
		if err := p.checkBasis(s); err != nil {
			return err
		}
	}
	return nil
}

// checkBasis 复用各领域的全期核准规则，原始错误保留给内部流程分类。
func (p CoveragePlan) checkBasis(s SegmentBasis) error {
	a := s.Assignment
	if err := CheckReferenceCoverage(a, s.References); err != nil {
		return fmt.Errorf("岗位名额或工资组 %w", err)
	}
	if err := CheckDutyCoverage(a, p.Duties); err != nil {
		return fmt.Errorf("责任依据 %w", err)
	}
	if err := CheckCostCoverage(a, s.Source, s.Object, s.Costs); err != nil {
		return fmt.Errorf("成本分摊 %w", err)
	}
	if err := p.checkCalendar(s); err != nil {
		return fmt.Errorf("工作日历 %w", err)
	}
	// 主核算要使用包含未来改隶的实际路径。
	rows, err := ExpandBooks(a, p.Org, p.Business, p.Books)
	if err != nil {
		return fmt.Errorf("组织或账套映射 %w", err)
	}
	return CheckPrimaryBook(a, rows)
}

// checkCalendar 同一企业及工资账套必须使用各自核准的时区。
func (p CoveragePlan) checkCalendar(s SegmentBasis) error {
	a := s.Assignment
	if err := CheckCalendar(a, s.Calendars); err != nil {
		return err
	}
	for _, c := range s.Calendars {
		if !intersectsWindow(c.Period, a.Period) {
			continue
		}
		// 账套时区由账套自身决定，不能被属地配置覆盖。
		if c.BusinessZone != p.Org.Zone {
			return orgfacts.ErrConflict
		}
		for _, l := range p.Books {
			if l.Mapping.TenantID == int64(a.TenantID) && l.Mapping.BookID == a.BookID && l.Zone != c.BookZone {
				return orgfacts.ErrConflict
			}
		}
	}
	return nil
}
