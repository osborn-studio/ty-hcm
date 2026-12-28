// 名册只对观察副本应用截止，确认前不改实占和原任职的自然期间。
package directory

import (
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/perstore"
)

// exitPeriods 跨日查询批量加载各工作自己的有效截止。
func (f *rosterFacts) exitPeriods() error {
	cuts, err := perstore.LoadExitSchedules(f.ctx, f.Tx.Client(), f.access.q.Tenant, f.jobs)
	if err != nil {
		return err
	}
	f.exits = cuts
	return nil
}

// rosterWork 已经自然结束的段保持原止日，待确认不提前进入已离职和已结束历史列表。
func (f *rosterFacts) rosterWork(seg *ent.HcmPerSegment, job *ent.HcmPerEmployment) (*ent.HcmPerSegment, *ent.HcmPerEmployment) {
	cut, ok := f.exits[job.ID]
	if !ok || f.query.View == "EXITED" || f.query.View == "HISTORY" {
		return seg, job
	}
	s, j := *seg, *job
	if s.ValidUntil == nil || s.ValidUntil.After(cut.Until) {
		s.ValidUntil = &cut.Until
	}
	if j.ValidUntil == nil || j.ValidUntil.After(cut.Until) {
		j.ValidUntil = &cut.Until
	}
	return &s, &j
}
