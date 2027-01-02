// 停权时已经结束过旧登录的，本人重新登录一次就能补交，不再让他登录第二次。
package data

import (
	"context"

	"go-wind-admin/app/admin/service/internal/data/ent"
	epoch "go-wind-admin/app/admin/service/internal/data/ent/hcmaccountepoch"
)

// loginEnded 上次结束登录不早于每一份工作的实际停权时为真，现在的登录都是停权以后新开的。
// 没有结束过登录、查不到档案或还有工作没停权，一律为假，照旧结束现有登录。
func (e SelfEntry) loginEnded(ctx context.Context, tx *ent.Tx) (bool, error) {
	row, err := tx.HcmAccountEpoch.Query().Where(epoch.ID(e.Access.UserID), epoch.Version(e.Access.Epoch)).ForUpdate().Only(ctx)
	if err != nil || row.InvalidatedAt == nil {
		return false, err
	}
	root, err := (reviewDocket{row: e.Row}).profileRoot(ctx, tx)
	if err != nil || root == 0 {
		return false, err
	}
	return ProfileWorkQuery{Tenant: e.Row.TenantID, Person: root, At: *row.InvalidatedAt}.stopped(ctx, tx)
}

// stopped 本人至少有过一份工作，并且每一份都在查询时刻以前实际停权。
// 只看停权时刻，不看最后工作日：逾期批准的，最后工作日早已过去，当时的登录却还开着。
func (q ProfileWorkQuery) stopped(ctx context.Context, tx *ent.Tx) (bool, error) {
	jobs, err := q.lockJobs(ctx, tx)
	if err != nil || len(jobs) == 0 {
		return false, err
	}
	cuts, err := q.cutoffs(ctx, tx, jobs)
	if err != nil {
		return false, err
	}
	for _, job := range jobs {
		// 没有离职安排的历史工作查不到停权时刻，按没有停权处理。
		if cut := cuts[job.ID]; cut == nil || cut.CutAt == nil || cut.CutAt.After(q.At) {
			return false, nil
		}
	}
	return true, nil
}
