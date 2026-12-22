// Package orgmapping 核对组织版本生效前后已有账套范围，不创建核算关系。
package orgmapping

import (
	"errors"
	"math"
	"time"

	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/orgperiod"
)

// ErrConflict 统一隐藏无权账套、组织及区间的明细。
var ErrConflict = errors.New("组织有效期与账套映射冲突")

// Query 由已核准的企业及本次拟定的完整时间线构成。
type Query struct {
	TenantID uint32           // 已核验的企业
	Root     uint32           // 企业组织树根
	Zone     string           // 企业业务日期采用的核准时区
	At       time.Time        // 本次核对开始时刻，已结束的旧段不重算
	Rows     []orgperiod.Node // 组织版本及预约内容
}

// mapped 保存一份原始映射和所属账套的核算日历。
type mapped struct {
	link *ent.HcmBookOrg // 受控来源，只读
	zone *time.Location  // 所属账套时区
}

// Check 只核对本企业启用账套的当前及预约范围，冲突时不返回部分计数。
func Check(q Query, mappings []*ent.HcmBookOrg, books []*ent.HcmBook) (int, error) {
	periods, err := q.periods()
	// 先拒绝未核准组织版本与企业日历。
	if err != nil {
		return 0, err
	}
	selected, count, err := q.selectLinks(mappings, books)
	// 账套不明时禁止静默忽略受影响的业务。
	if err != nil {
		return 0, err
	}
	// 按组织生效边界分别展开，再由原主核算规则核对精确时刻。
	for _, part := range periods {
		if err = part.check(q, selected); err != nil {
			return 0, err
		}
	}
	return count, nil
}

// calendar 企业和账套必须指定独立于本机的时区。
func calendar(zone string) (*time.Location, error) {
	if zone == "" || zone == "Local" {
		return nil, ErrConflict
	}
	loc, err := time.LoadLocation(zone)
	// 不识别的时区不可按世界时补算。
	if err != nil {
		return nil, ErrConflict
	}
	return loc, nil
}

// calendars 停用账套保留存在标记，避免把未知账套当作停用。
func (q Query) calendars(books []*ent.HcmBook) (map[int64]*time.Location, error) {
	zones := map[int64]*time.Location{}
	// 一次建立账套索引，避免多条映射重复加载核算日历。
	for _, b := range books {
		// 拒绝不属于本次企业的来源及同编号歧义。
		loc, err := q.bookCalendar(b)
		if err != nil {
			return nil, err
		}
		if _, duplicate := zones[b.ID]; duplicate {
			return nil, ErrConflict
		}
		zones[b.ID] = loc
	}
	return zones, nil
}

// bookCalendar 只有本企业明确启用的账套才能参与计算。
func (q Query) bookCalendar(b *ent.HcmBook) (*time.Location, error) {
	if b == nil || b.ID <= 0 || b.TenantID != int64(q.TenantID) {
		return nil, ErrConflict
	}
	// 停用账套不会产生有效范围，未知状态拒绝本次变更。
	switch b.Status {
	case "DISABLED":
		return nil, nil
	case "ENABLED":
		return calendar(b.TimeZone)
	}
	return nil, ErrConflict
}

// selectLinks 保留每条明细，账套数按稳定标识去重。
func (q Query) selectLinks(rows []*ent.HcmBookOrg, books []*ent.HcmBook) ([]mapped, int, error) {
	zones, err := q.calendars(books)
	// 来源账套异常时中止，不返回部分可用映射。
	if err != nil {
		return nil, 0, err
	}
	used := map[int64]bool{}
	var selected []mapped
	// 已结束和停用的映射不参与未来变化的判断。
	for _, r := range rows {
		loc, err := q.location(r, zones)
		// 合格的当前及未来映射分别登记，冲突不降级为空范围。
		if err != nil {
			return nil, 0, err
		}
		if loc != nil {
			selected = append(selected, mapped{link: r, zone: loc})
			used[r.BookID] = true
		}
	}
	return selected, len(used), nil
}

// location 只有本企业真实存在且尚未结束的映射才可进入计算。
func (q Query) location(r *ent.HcmBookOrg, zones map[int64]*time.Location) (*time.Location, error) {
	if r == nil || r.TenantID != int64(q.TenantID) {
		return nil, ErrConflict
	}
	// 旧月份已结束的引用不以今日组织或账套补值。
	if r.ValidUntil != nil && !r.ValidUntil.After(q.At) {
		return nil, nil
	}
	zone, found := zones[r.BookID]
	// 组织编号须可无损转换为平台的稳定编号。
	if !found || r.OrgID <= 0 || r.OrgID > math.MaxUint32 {
		return nil, ErrConflict
	}
	// 截断为当前核对区间前先检查原始时刻。
	if r.ValidFrom.IsZero() || r.ValidUntil != nil && !r.ValidUntil.After(r.ValidFrom) {
		return nil, ErrConflict
	}
	return zone, nil
}
