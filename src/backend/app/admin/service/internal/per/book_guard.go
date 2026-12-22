// 按企业时区组织变更和账套实际时刻映射主核算，汇总不能产生核算权。
package per

import (
	"slices"
	"strings"
	"time"

	"go-wind-admin/app/admin/service/internal/bookrule"
	"go-wind-admin/app/admin/service/internal/orgfacts"
	"go-wind-admin/app/admin/service/internal/orgperiod"
)

// BookLink 由已启用账套及只读映射还原，Units 由实际父链重建。
type BookLink struct {
	Mapping  bookrule.Mapping // 原始映射时刻
	Org      uint32           // 映射根
	Children bool             // 是否含下级
	Zone     string           // 账套时区
	Revision int64            // 依据版本
	Evidence string           // 批准凭证
	Begin    DayDecision      // 起点日内归属
	End      DayDecision      // 终点日内归属
}

// ExpandBooks 按完整任职期还原组织及映射，不使用今天的组织路径裁剪历史。
func ExpandBooks(a orgfacts.Assignment, plan OrgPlan, business string, links []BookLink) ([]PrimaryBook, error) {
	if a.TenantID == 0 || a.TenantID != plan.Tenant || strings.TrimSpace(business) == "" {
		return nil, orgfacts.ErrInvalid
	}
	batches, err := plan.batches(a)
	if err != nil {
		return nil, err
	}
	var out []PrimaryBook
	// 每段先选出实际覆盖任职组织的映射。
	for _, b := range batches {
		rows, err := b.expand(links, business)
		if err != nil {
			return nil, err
		}
		out = append(out, rows...)
	}
	return out, nil
}

// bookBatch 按一组不变的组织上下级关系批量核对。
type bookBatch struct {
	a    orgfacts.Assignment // 任职
	zone string              // 企业时区
	path []uint32            // 当期组织路径
	part orgfacts.Period     // 组织版本段
}

// batches 仅保留真实父链变化，不能把无关组织的换版当作核算切换。
func (plan OrgPlan) batches(a orgfacts.Assignment) ([]bookBatch, error) {
	parts, err := timelineParts(a.Period, plan.boundaries())
	if err != nil {
		return nil, err
	}
	view := plan.view()
	var out []bookBatch
	// 合并相邻且父链一致的切片。
	for _, p := range parts {
		path, err := view.path(p.From, a.OrgID)
		if err != nil {
			return nil, err
		}
		if n := len(out); n > 0 && slices.Equal(out[n-1].path, path) {
			out[n-1].part.Until = p.Until
			continue
		}
		out = append(out, bookBatch{a, plan.Zone, path, p})
	}
	return out, nil
}

// path 从任职日真实版本核对祖先。
func (v orgView) path(day string, id uint32) ([]uint32, error) {
	nodes, err := v.at(day, id)
	if err != nil {
		return nil, err
	}
	return orgperiod.Path(nodes, id)
}

// expand 主核算重叠先按真实时刻检查，再按批准的业务日校验覆盖。
func (b bookBatch) expand(links []BookLink, business string) ([]PrimaryBook, error) {
	var exact []bookrule.Mapping
	var selected []BookLink
	for _, l := range links {
		m, ok, err := b.clip(l, business)
		if err != nil {
			return nil, err
		}
		if ok {
			exact = append(exact, m)
			selected = append(selected, l)
		}
	}
	// 先核对时刻冲突，再计算责任日。
	if len(exact) > 0 && bookrule.Check(exact) != nil {
		return nil, orgfacts.ErrConflict
	}
	return approvedDays(selected, exact)
}

// approvedDays 逐一核对实际适用的责任日。
func approvedDays(links []BookLink, exact []bookrule.Mapping) ([]PrimaryBook, error) {
	var out []PrimaryBook
	for i, l := range links {
		r, err := l.mapDays(exact[i])
		if err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, nil
}

// includes 跨业务的映射与不含下级的祖先都不能充当当前任职依据。
func (b bookBatch) includes(l BookLink, business string) bool {
	return l.Mapping.TenantID == int64(b.a.TenantID) && l.Mapping.Business == business &&
		(l.Org == b.a.OrgID || l.Children && slices.Contains(b.path, l.Org))
}

// clip 核验原始起止后再取交集，防止用任职首日补缺失的起点。
func (b bookBatch) clip(l BookLink, business string) (bookrule.Mapping, bool, error) {
	m := l.Mapping
	if !b.includes(l, business) {
		return m, false, nil
	}
	m.Units = []int64{int64(b.a.OrgID)}
	if bookrule.Check([]bookrule.Mapping{m}) != nil {
		return m, false, orgfacts.ErrInvalid
	}
	return b.intersection(m, l.Zone)
}

// intersection 仅截取真实存在的时刻区间。
func (b bookBatch) intersection(m bookrule.Mapping, zone string) (bookrule.Mapping, bool, error) {
	from, err := b.boundary(b.part.From, zone)
	if err != nil {
		return m, false, err
	}
	if m.From.Before(from) {
		m.From = from
	}
	// 长期任职保留真实终点。
	if b.part.Until != "" {
		until, err := b.boundary(b.part.Until, zone)
		if err != nil {
			return m, false, err
		}
		if m.Until.IsZero() || m.Until.After(until) {
			m.Until = until
		}
	}
	return m, m.Until.IsZero() || m.From.Before(m.Until), nil
}

// boundary 组织改隶以企业零点生效，工资核算期边界按所属账套当地零点。
func (b bookBatch) boundary(day, bookZone string) (time.Time, error) {
	zone := b.zone
	if day == b.a.Period.From || day == b.a.Period.Until {
		zone = bookZone
	}
	loc, err := time.LoadLocation(zone)
	if err != nil || zone == "" || zone == "Local" {
		return time.Time{}, orgfacts.ErrInvalid
	}
	// 部分属地的自然日可能没有当地零点。
	v, err := time.ParseInLocation(time.DateOnly, day, loc)
	if err != nil || !isMidnight(v, day) {
		return time.Time{}, orgfacts.ErrInvalid
	}
	return v, nil
}

// mapDays 日内起止无核准决定则待核，绝不按 UTC 日期直接截断。
func (l BookLink) mapDays(m bookrule.Mapping) (PrimaryBook, error) {
	out := PrimaryBook{BookID: m.BookID, GroupOnly: m.Purpose == "SUMMARY", Revision: l.Revision, Evidence: l.Evidence}
	cal := CalendarBasis{BookZone: l.Zone}
	first, err := cal.BookDay(m.From, l.Begin)
	if err != nil {
		return out, err
	}
	// 保留开放末段。
	out.Period.From = first
	if !m.Until.IsZero() {
		out.Period.Until, err = cal.BookDay(m.Until, l.End)
		if err != nil {
			return out, err
		}
	}
	if !validWindow(out.Period) {
		return out, orgfacts.ErrConflict
	}
	return out, nil
}
