// 改期新增日期只在企业锁内试算，复用正式编制分配而不写预留。
package data

import (
	"context"
	"time"

	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/orgfacts"
	"go-wind-admin/app/admin/service/internal/per"
)

// Availability 返回整段缺额日；complete 为否表示期间本身无法判定。
func (q SeatOrder) Availability(ctx context.Context, tx *ent.Tx) ([]string, bool, error) {
	first, until, ok := availabilityWindow(q.Jobs)
	if !ok || tx == nil {
		return nil, false, nil
	}
	limits, err := q.limits(ctx, tx)
	if err != nil {
		return nil, false, err
	}
	ledger, err := q.ledger(ctx, tx)
	if err != nil {
		return nil, false, err
	}
	return q.missingDays(ledger, limits, first, until), true, nil
}

// availabilityWindow 只读改期当前只有一段半开新增期间，免占也保留真实岗位核对。
func availabilityWindow(jobs []SeatJob) (time.Time, time.Time, bool) {
	if len(jobs) != 1 {
		return time.Time{}, time.Time{}, false
	}
	p := jobs[0].Need.Period
	first, err := time.Parse(time.DateOnly, p.From)
	if err != nil || p.Until == "" {
		return time.Time{}, time.Time{}, false
	}
	until, err := time.Parse(time.DateOnly, p.Until)
	return first, until, err == nil && first.Before(until)
}

// missingDays 额度和占用只查一次，逐日仍调用正式 PlanSeats，不复制分配规则。
func (q SeatOrder) missingDays(ledger seatLedger, limits []per.SeatLimit, first, until time.Time) []string {
	var missing []string
	for day := first; day.Before(until); day = day.AddDate(0, 0, 1) {
		daily := q
		daily.Jobs = append([]SeatJob(nil), q.Jobs...)
		daily.Jobs[0].Need.Period = orgfacts.Period{From: day.Format(time.DateOnly), Until: day.AddDate(0, 0, 1).Format(time.DateOnly)}
		// 此处只核当天的额度，其他日期已预占的部分不能被试算成待释放。
		daily.Jobs[0].Need.Scope = daily.Jobs[0].Need.Period
		if _, err := daily.plan(ledger, limits); err != nil {
			missing = append(missing, day.Format(time.DateOnly))
		}
	}
	return missing
}
