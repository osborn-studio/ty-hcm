// 按雇佣号批量还原名册观察期间，不把尚未批准的改动当作有效安排。
package perstore

import (
	"context"
	"go-wind-admin/app/admin/service/internal/data/ent"
	b "go-wind-admin/app/admin/service/internal/data/ent/hcmbook"
	c "go-wind-admin/app/admin/service/internal/data/ent/hcmperexitcurrent"
	"go-wind-admin/app/admin/service/internal/orgclock"
	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/app/admin/service/internal/roles"
	"time"
)

// RosterCut 工作所在账套的首个不在册日，版本和代次供名册水位复核。
type RosterCut struct {
	per.ExitSchedule           // 最新批准生效的安排。
	From             string    // 本次安排获准生效的账套业务日。
	Until            time.Time // 当地业务日期，以 UTC 零点传输，不是实际停权时刻。
	Version          int64     // 现行安排并发版本。
	Epoch            int64     // 生效截止代次。
	Revision         int64     // 此安排的有效修订。
}

// LoadExitSchedules 在同一读事务按雇佣编号取唯一现行截止，未命中的雇佣按自身期间。
func LoadExitSchedules(ctx context.Context, db *ent.Client, tenant int64, jobs map[int64]*ent.HcmPerEmployment) (map[int64]RosterCut, error) {
	if len(jobs) == 0 {
		return nil, nil
	}
	var ids []int64
	for id, j := range jobs {
		if j == nil || id != j.ID || j.TenantID != tenant {
			return nil, roles.ErrConflict
		}
		ids = append(ids, id)
	}
	// 原始工作不受其他账套同人的离职影响。
	rows, err := db.HcmPerExitCurrent.Query().Where(c.TenantID(tenant), c.EmploymentIDIn(ids...), c.ClosedAtIsNil()).All(ctx)
	if err != nil || len(rows) == 0 {
		return nil, err
	}
	zones, err := exitZones(ctx, db, tenant, rows)
	if err != nil {
		return nil, err
	}
	return indexExitSchedules(jobs, rows, zones)
}

// exitZones 跨账套汇总仍按原公司账套的属地日历。
func exitZones(ctx context.Context, db *ent.Client, tenant int64, rows []*ent.HcmPerExitCurrent) (map[int64]string, error) {
	var books []int64
	for _, row := range rows {
		books = append(books, row.BookID)
	}
	list, err := db.HcmBook.Query().Where(b.TenantID(tenant), b.IDIn(books...)).Select(b.FieldID, b.FieldTimeZone).All(ctx)
	if err != nil {
		return nil, err
	}
	zones := map[int64]string{}
	for _, book := range list {
		zones[book.ID] = book.TimeZone
	}
	return zones, nil
}

// indexExitSchedules 取消、已封存安排不得作为新截止，不能以人员号替代多份工作。
func indexExitSchedules(jobs map[int64]*ent.HcmPerEmployment, rows []*ent.HcmPerExitCurrent, zones map[int64]string) (map[int64]RosterCut, error) {
	cuts := map[int64]RosterCut{}
	for _, row := range rows {
		j := jobs[row.EmploymentID]
		if j == nil || zones[row.BookID] == "" || cuts[j.ID].Revision != 0 {
			return nil, roles.ErrConflict
		}
		s := per.ExitSchedule{Tenant: uint32(j.TenantID), Employment: j.EmploymentNo, Zone: zones[row.BookID], State: row.State, LastDay: row.LastDay.Format(time.DateOnly)}
		// 只取安排的次日，不把查询服务器当天当作公司最后工作日。
		if _, err := s.At(row.LastDay); err != nil {
			return nil, roles.ErrConflict
		}
		until := row.LastDay.AddDate(0, 0, 1)
		// 使用安排创建日，后续交接或收权时间不能改变原批准日。
		from, err := orgclock.Day(row.CreatedAt, s.Zone)
		if err != nil {
			return nil, err
		}
		cuts[j.ID] = RosterCut{ExitSchedule: s, From: from, Until: until, Version: row.Version, Epoch: row.CutoffEpoch, Revision: row.RevisionID}
	}
	return cuts, nil
}
