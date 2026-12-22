// 组织日历的分段和原始账套映射的时刻求交，全过程不修改来源。
package orgmapping

import (
	"maps"
	"slices"
	"time"

	"go-wind-admin/app/admin/service/internal/bookrule"
	"go-wind-admin/app/admin/service/internal/orgclock"
	"go-wind-admin/app/admin/service/internal/orgperiod"
)

// period 一段组织结构不变的区间，起始包含、截止不包含。
type period struct {
	day   string    // 企业业务日
	begin time.Time // 本段开始核对的原时刻
	end   time.Time // 下一组织版本生效时刻，零值代表长期
}

// days 同日父子变动一次生效，只取本次核对时刻及以后的边界。
func (q Query) days(today string) []string {
	days := map[string]bool{today: true}
	// 同一日有多笔变更时只建立一个时间分段。
	for _, node := range q.Rows {
		// 无后继版本时也必须在旧版到期日重新核验。
		if node.From > today {
			days[node.From] = true
		}
		if node.Until > today {
			days[node.Until] = true
		}
	}
	return slices.Sorted(maps.Keys(days))
}

// periods 逐个企业日历零点构造分界，不能将本地日按固定二十四小时递推。
func (q Query) periods() ([]period, error) {
	loc, err := calendar(q.Zone)
	// 组织变更按完整时间线校验，账套范围只处理当前及以后。
	if err != nil || q.TenantID == 0 || q.At.IsZero() || orgperiod.Validate(q.Rows, q.Root) != nil {
		return nil, ErrConflict
	}
	today := q.At.In(loc).Format(time.DateOnly)
	parts := []period{{day: today, begin: q.At}}
	// 首段以受理时刻为起点，不重算该日已经结束的映射。
	for _, day := range q.days(today)[1:] {
		from, err := orgclock.Start(day, q.Zone)
		// 不存在的本地日期不能自动移动到相邻营业日。
		if err != nil {
			return nil, ErrConflict
		}
		parts[len(parts)-1].end = from
		parts = append(parts, period{day: day, begin: from})
	}
	return parts, nil
}

// intersection 将原始映射裁剪到本组织版本内，按账套时区保留同一瞬间。
func (p period) intersection(m mapped) (bookrule.Mapping, bool) {
	r := m.link
	start, end := r.ValidFrom, p.end
	// 映射与组织版本取较迟起点、较早终点。
	if start.Before(p.begin) {
		start = p.begin
	}
	if r.ValidUntil != nil && (end.IsZero() || r.ValidUntil.Before(end)) {
		end = *r.ValidUntil
	}
	// 刚好相接的两个区间没有交集。
	if !end.IsZero() {
		// 开始时刻已到或超过分段截止时刻时不加入检查。
		if !end.After(start) {
			return bookrule.Mapping{}, false
		}
		end = end.In(m.zone)
	}
	return bookrule.Mapping{TenantID: r.TenantID, BookID: r.BookID, Business: r.Business, Purpose: r.Purpose, From: start.In(m.zone), Until: end}, true
}

// check 只在该段存在实际映射时还原组织，未映射的新增节点不自行产生主核算。
func (p period) check(q Query, links []mapped) error {
	var mappings []bookrule.Mapping
	var view tree
	// 对本段没有交集的映射无需构造分支。
	for _, m := range links {
		entry, ok := p.intersection(m)
		if !ok {
			continue
		}
		// 当前时间段只构造一次树。
		if view == nil {
			view = p.snapshot(q)
		}
		entry.Units = view.units(uint32(m.link.OrgID), m.link.IncludeChildren)
		mappings = append(mappings, entry)
	}
	// 无效映射根的空范围和重复主核算共用已有校验。
	if bookrule.Check(mappings) != nil {
		return ErrConflict
	}
	return nil
}

// tree 保存该时段启用组织的直接子节点索引。
type tree map[uint32][]uint32

// snapshot 核对索引仅依赖企业日历下的稳定编号。
func (p period) snapshot(q Query) tree {
	rows, err := orgperiod.At(q.Rows, q.Root, p.day)
	// 存在映射却没有有效组织依据时交给原规则拒绝。
	if err != nil {
		return nil
	}
	branch := tree{}
	// 首次遇到有效节点时登记编号，叶节点也可独立核算。
	for _, row := range rows {
		if row.Status != "ON" {
			continue
		}
		// 子节点先于父节点遍历时，不覆盖已登记的下级。
		if _, known := branch[row.ID]; !known {
			branch[row.ID] = nil
		}
		branch[row.ParentID] = append(branch[row.ParentID], row.ID)
	}
	return branch
}

// units 仅在核准包含下级时展开，以组织编号判断映射根是否仍然有效。
func (tr tree) units(root uint32, descend bool) []int64 {
	if _, found := tr[root]; !found {
		return nil
	}
	ids := []int64{int64(root)}
	// 组织版本已排除环和重复编号，可按层展开。
	for i := 0; descend && i < len(ids); i++ {
		// 每个稳定编号只会沿唯一父链进入一次范围。
		for _, child := range tr[uint32(ids[i])] {
			ids = append(ids, int64(child))
		}
	}
	return ids
}
