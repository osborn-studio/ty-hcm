// 对同一筛选下全部可见的正式任职计量，不按页或店累加。
package directory

import (
	api "go-wind-admin/api/gen/go/hcm/service/v1"
	"go-wind-admin/app/admin/service/internal/orgfacts"
	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/app/admin/service/internal/roles"
)

// addVisibleShare 每个可见交集都必须获准读取核准量和实际期间。
func (x *rosterSession) addVisibleShare(f rosterFact, p rosterPermit, span orgfacts.Period) {
	if f.person == nil {
		return
	}
	if f.assignment.Kind == "SECONDMENT" {
		x.visibleLoans[f.assignment.Segment] = true
	}
	// 不合并不同许可的字段用途。
	if p.mode("fte") != "read" || p.mode("period") != "read" {
		x.withholdFTE = true
		return
	}
	a := f.assignment
	a.BookID, a.Period = x.Actor.BookID, span
	x.shares = append(x.shares, a)
}

// rosterTotals 人数与段数沿用原查询，期间配额按核准份额去重。
func (x *rosterSession) rosterTotals(out *api.PersonnelRosterReply, key string) (*api.PersonnelRosterReply, error) {
	if x.withholdFTE || len(x.shares) == 0 {
		return out, nil
	}
	scope := orgfacts.Scope{TenantID: x.Actor.TenantID, BookID: x.Actor.BookID, Period: x.span}
	visible := x.selectedShares(key, &scope)
	if len(visible) == 0 {
		return out, nil
	}
	// 按全部可见交集而非本页条数汇总。
	periods, err := per.VisibleQuantities(scope, visible)
	if err != nil {
		return nil, roles.ErrConflict
	}
	return quantityReply(out, periods)
}

// quantityReply 只公开日界和汇总量，不附原段键或原店资料。
func quantityReply(out *api.PersonnelRosterReply, periods []orgfacts.FTE) (*api.PersonnelRosterReply, error) {
	for _, p := range periods {
		last, err := per.InclusiveLast(p.Period)
		if err != nil {
			return nil, roles.ErrConflict
		}
		out.FtePeriods = append(out.FtePeriods, &api.PersonnelFtePeriod{First: p.Period.From, Last: last, Value: p.Value})
	}
	return out, nil
}

// selectedShares 原职不可见时，核准过的接收店只参与其自己的可见交集。
func (x *rosterSession) selectedShares(key string, s *orgfacts.Scope) []orgfacts.Assignment {
	var rows []orgfacts.Assignment
	used := map[uint32]bool{}
	for _, a := range x.shares {
		if key != "" && a.Person != x.rows[key].item.Person {
			continue
		}
		// 汇总的门店集合只由获权行推导。
		if !used[a.OrgID] {
			s.OrgIDs = append(s.OrgIDs, a.OrgID)
			used[a.OrgID] = true
		}
		rows = append(rows, a)
	}
	return rows
}
