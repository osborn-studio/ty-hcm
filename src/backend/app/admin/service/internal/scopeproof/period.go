// 失效时点按成员、角色、具体事项和业务日共同确定。
package scopeproof

import (
	"time"

	"go-wind-admin/app/admin/service/internal/data/ent"
)

// deadline 上限、分配及成员范围不得交换角色，也不得仅根据业务日期放行。
func (s *reader) deadline(sc *ent.HcmMemberScope, g *ent.HcmGrant) (time.Time, bool) {
	a := s.assignments[sc.AssignmentID]
	if a == nil || a.RoleID != sc.RoleID || a.RoleID != g.RoleID {
		return time.Time{}, false
	}
	// 可见资格取当前时刻。截止时刻均不含当刻。
	if s.k.At.Before(sc.ValidFrom) || s.k.At.Before(g.ValidFrom) {
		return time.Time{}, false
	}
	dateUntil, ok := s.businessDay(sc)
	if !ok {
		return time.Time{}, false
	}
	// 时间窗中的任何一项都可以提前结束本次资格。
	end := earliest(dateUntil, &s.end, s.roleEnds[a.RoleID], &a.ValidUntil, a.RevokedAt, &g.ValidUntil, g.RevokedAt, &sc.ValidUntil, sc.RevokedAt)
	// 已预约的组织调动也会使后续新增的原范围按时失效。
	end, ok = s.organizations.Until(sc, a.CreatedAt, end)
	return end, ok && s.k.At.Before(end) && !g.ValidUntil.IsZero() && !sc.ValidUntil.IsZero()
}

// bookZone 同次读取、同名时区共享只读日历，成员有效期仍逐份核对。
func (s *reader) bookZone() *time.Location {
	name := s.book.TimeZone
	if name == "" || name == "Local" {
		return nil
	}
	if s.zone != nil && s.zone.String() == name {
		return s.zone
	}
	// 账套时区有变时重新验证，不能沿用旧日历。
	loc, err := time.LoadLocation(name)
	if err != nil {
		return nil
	}
	s.zone = loc
	return loc
}

// businessDay 业务日含首尾，按当地次日零点计算开区间终点。
func (s *reader) businessDay(sc *ent.HcmMemberScope) (time.Time, bool) {
	loc := s.bookZone()
	if loc == nil {
		return time.Time{}, false
	}
	// 数据库日期只取日历值，不在两个时区间平移。
	first, last := sc.DateFrom, sc.DateTo
	from := time.Date(first.Year(), first.Month(), first.Day(), 0, 0, 0, 0, loc)
	until := time.Date(last.Year(), last.Month(), last.Day()+1, 0, 0, 0, 0, loc)
	return until, !first.IsZero() && !s.k.At.Before(from) && s.k.At.Before(until)
}
