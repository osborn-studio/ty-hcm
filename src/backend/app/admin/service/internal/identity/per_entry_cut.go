// 本人入口跟随当前工作截止，按原工作账套日计算，独立于停权作业执行时点。
package identity

import (
	"context"
	"go-wind-admin/app/admin/service/internal/data/ent"
	d "go-wind-admin/app/admin/service/internal/data/ent/hcmperdocket"
	j "go-wind-admin/app/admin/service/internal/data/ent/hcmperemployment"
	"go-wind-admin/app/admin/service/internal/perstore"
	"time"
)

// EntryCut 限定正在复核的企业及服务时刻。
type EntryCut struct {
	Tenant int64     // 当前登录企业
	At     time.Time // 服务端授权时刻
}

// Ended 从已经获准的本人单据中排除对应工作已截止的项，不连带其他公司待入职单。
func (q EntryCut) Ended(ctx context.Context, db *ent.Client, ids []int64) (map[int64]bool, error) {
	docs, err := db.HcmPerDocket.Query().Where(d.TenantID(q.Tenant), d.Kind("ENTRY"), d.CaseIDIn(ids...), d.StageIn("APPLIED", "COMPLETED")).Select(d.FieldCaseID, d.FieldRevisionID).All(ctx)
	if err != nil || len(docs) == 0 {
		return nil, err
	}
	jobs := map[int64]int64{}
	var keys []int64
	for _, doc := range docs {
		jobs[doc.RevisionID] = doc.CaseID
		keys = append(keys, doc.RevisionID)
	}
	// 依据对应的任职判断是否已过截止。
	rows, err := db.HcmPerEmployment.Query().Where(j.TenantID(q.Tenant), j.RevisionIDIn(keys...)).Select(j.FieldID, j.FieldTenantID, j.FieldEmploymentNo, j.FieldRevisionID).All(ctx)
	if err != nil {
		return nil, err
	}
	return q.jobCuts(ctx, db, rows, jobs)
}

// jobCuts 仅按已经映射到本人单据的工作读取现行截止。
func (q EntryCut) jobCuts(ctx context.Context, db *ent.Client, rows []*ent.HcmPerEmployment, jobs map[int64]int64) (map[int64]bool, error) {
	active := map[int64]*ent.HcmPerEmployment{}
	cases := map[int64]int64{}
	for _, job := range rows {
		active[job.ID] = job
		cases[job.ID] = jobs[job.RevisionID]
	}
	cuts, err := perstore.LoadExitSchedules(ctx, db, q.Tenant, active)
	if err != nil {
		return nil, err
	}
	return q.hidden(cases, cuts)
}

// hidden 追认、改期、撤销均只承认现行的获批截止。
func (q EntryCut) hidden(jobs map[int64]int64, cuts map[int64]perstore.RosterCut) (map[int64]bool, error) {
	out := map[int64]bool{}
	for job, cut := range cuts {
		state, err := cut.At(q.At)
		if err != nil {
			return nil, err
		}
		if state.OffRoster {
			out[jobs[job]] = true
		}
	}
	return out, nil
}
