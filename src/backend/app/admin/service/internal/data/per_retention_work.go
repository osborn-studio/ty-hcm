// 按实际雇佣及当前有效安排读取 0051～0053 结果，只读已持锁业务，不改写来源。
package data

import (
	"context"
	"time"

	"go-wind-admin/app/admin/service/internal/data/ent"
	j "go-wind-admin/app/admin/service/internal/data/ent/hcmperemployment"
	e "go-wind-admin/app/admin/service/internal/data/ent/hcmperexitcurrent"
	p "go-wind-admin/app/admin/service/internal/data/ent/hcmperperson"
	"go-wind-admin/app/admin/service/internal/orgclock"
	"go-wind-admin/app/admin/service/internal/per"
)

// retentionWork 不按自然人合并不同公司的不同工作。
type retentionWork struct {
	jobs   map[int64]*ent.HcmPerEmployment  // 工作及实际生效区间
	people map[int64]*ent.HcmPerPerson      // 永久主体
	exits  map[int64]*ent.HcmPerExitCurrent // 当前唯一安排
}

// workID 正式工作可由成功原单回查，冲突关联不得静默切换。
func workID(v *ent.HcmPerRetention, doc *ent.HcmPerDocket) int64 {
	if v.EmploymentID != nil {
		return *v.EmploymentID
	}
	if doc != nil && doc.EmploymentID != nil {
		return *doc.EmploymentID
	}
	return 0
}

// workFacts 一次收集本批全部关联，再批量核对修订和执行。
func (f *retentionBatch) workFacts(ctx context.Context, tx *ent.Tx, rows []*ent.HcmPerRetention) error {
	ids, revisions := f.sources(rows)
	return f.collectResults(ctx, tx, ids, revisions)
}

// sources 合并原用途及成功入职后才有的工作编号。
func (f *retentionBatch) sources(rows []*ent.HcmPerRetention) ([]int64, []int64) {
	var ids, revisions []int64
	for _, v := range rows {
		if v.EmploymentID != nil {
			ids = append(ids, *v.EmploymentID)
		}
	}
	// 归单后建立的工作同样必须核验。
	for _, doc := range f.dockets {
		if doc != nil {
			revisions = append(revisions, doc.RevisionID)
			if doc.EmploymentID != nil {
				ids = append(ids, *doc.EmploymentID)
			}
		}
	}
	return ids, revisions
}

// collectResults 工作与单据共用一次批准结果读取。
func (f *retentionBatch) collectResults(ctx context.Context, tx *ent.Tx, ids, revisions []int64) error {
	if len(ids) > 0 {
		if err := f.employment(ctx, tx, ids); err != nil {
			return err
		}
	}
	for _, cut := range f.exits {
		if cut != nil {
			revisions = append(revisions, cut.RevisionID, cut.ApprovalID)
		}
	}
	return f.results(ctx, tx, revisions)
}

// employment 不加载姓名和备注，只核对雇佣归属及当前安排。
func (f *retentionBatch) employment(ctx context.Context, tx *ent.Tx, ids []int64) error {
	jobs, err := tx.HcmPerEmployment.Query().Where(j.TenantID(f.tenant), j.IDIn(ids...)).All(ctx)
	if err != nil {
		return err
	}
	f.jobs = retentionIndex(jobs, func(v *ent.HcmPerEmployment) int64 { return v.ID })
	var people []int64
	for _, job := range jobs {
		people = append(people, job.PersonID)
	}
	persons, err := tx.HcmPerPerson.Query().Where(p.TenantID(f.tenant), p.IDIn(people...)).Select(p.FieldID, p.FieldPersonKey).All(ctx)
	if err != nil {
		return err
	}
	f.people = retentionIndex(persons, func(v *ent.HcmPerPerson) int64 { return v.ID })
	// 已替代或撤销的旧安排不参与当前截止。
	cuts, err := tx.HcmPerExitCurrent.Query().Where(e.TenantID(f.tenant), e.EmploymentIDIn(ids...), e.ClosedAtIsNil()).All(ctx)
	if err != nil {
		return err
	}
	f.exits = retentionIndex(cuts, func(v *ent.HcmPerExitCurrent) int64 { return v.EmploymentID })
	return nil
}

// work 以当前确认结果和真实工作末日交叉校验，未确认逾期先封闭停删。
func (f *retentionBatch) work(v *ent.HcmPerRetention, doc *ent.HcmPerDocket, id int64, clock per.RetentionClock) PurgeDecision {
	job := f.jobs[id]
	if job == nil || job.EmployerKey != *v.CompanyKey || !f.owns(job, doc, *v.SubjectKey) {
		return PurgePending
	}
	cut, exists := f.exits[id]
	if !exists && job.ValidUntil == nil {
		return PurgeKeep
	}
	// 迟到确认、改期、撤销要在每次交付或清除前重新取数。
	if !retentionCut(cut, v.BookID, job.ValidFrom) || !f.authorized(cut) {
		return PurgePending
	}
	if cut.State == "PENDING" && job.ValidUntil == nil {
		return f.pendingExit(v, cut, clock)
	}
	if cut.State != "CONFIRMED" || job.ValidUntil == nil || !job.ValidUntil.Equal(cut.LastDay.AddDate(0, 0, 1)) {
		return PurgePending
	}
	due, err := clock.Work(cut.LastDay.Format(time.DateOnly), per.ExitCorrection{})
	return f.deadline(v, due, err)
}

// owns 资料归属与原工作不一致时不能认作新资料。
func (f *retentionBatch) owns(job *ent.HcmPerEmployment, doc *ent.HcmPerDocket, subject string) bool {
	person := f.people[job.PersonID]
	if person == nil || person.PersonKey != subject {
		return false
	}
	if doc == nil {
		return true
	}
	return doc.EmploymentID != nil && *doc.EmploymentID == job.ID && doc.PersonID != nil && *doc.PersonID == job.PersonID
}

// authorized 与离职方按相同修订、批准和实际执行核对，不调用反向加锁入口。
func (f *retentionBatch) authorized(cut *ent.HcmPerExitCurrent) bool {
	rev, approval, exec := f.revisions[cut.RevisionID], f.revisions[cut.ApprovalID], f.executions[cut.RevisionID]
	if !approvedExit(rev, approval, cut.BookID) || exec == nil || exec.BookID != cut.BookID {
		return false
	}
	if exec.HandlerCode != "PER_TERM" || exec.InitiatorBindingID != cut.SubmitBindingID {
		return false
	}
	// 不以审批通过推断离职已确认。
	return cut.State == "CONFIRMED" && exec.State == "APPLIED" && exec.FinishedAt != nil ||
		cut.State == "PENDING" && exec.State == "READY"
}

// pendingExit 未确认只限制实际使用窗口，不提前授权物理清除。
func (f *retentionBatch) pendingExit(v *ent.HcmPerRetention, cut *ent.HcmPerExitCurrent, clock per.RetentionClock) PurgeDecision {
	day := cut.LastDay.AddDate(0, 0, 1)
	at, err := orgclock.Start(day.Format(time.DateOnly), clock.Zone)
	if err != nil || !f.at.Before(at) {
		return PurgePending
	}
	if v.UseUntil == nil || at.Before(*v.UseUntil) {
		v.UseUntil = &at
	}
	return PurgeKeep
}

// retentionCut 停权时刻和指令必须属于本工作有效期内的同账安排。
func retentionCut(cut *ent.HcmPerExitCurrent, book int64, start time.Time) bool {
	return cut != nil && cut.CutAt != nil && cut.CutKey != nil && *cut.CutKey != "" && cut.BookID == book && !cut.LastDay.Before(start)
}

// approvedExit 原受理与安排所据批准有可能不是同一修订。
func approvedExit(rev, approval *ent.HcmRevision, book int64) bool {
	return rev != nil && approval != nil && rev.BookID == book && approval.BookID == book && rev.FormKey == "exit" &&
		rev.AcceptNo != nil && rev.ApprovalState == "APPROVED" && approval.ApprovalState == "APPROVED"
}
