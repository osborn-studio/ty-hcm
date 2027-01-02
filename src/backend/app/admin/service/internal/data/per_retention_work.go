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
	amendments map[int64]*ent.HcmPerDocket      // 已生效的改期或取消关联单
	jobs       map[int64]*ent.HcmPerEmployment  // 工作及实际生效区间
	people     map[int64]*ent.HcmPerPerson      // 永久主体
	roots      map[int64][]int64                // 各档案历次并入过的主档
	exits      map[int64]*ent.HcmPerExitCurrent // 当前唯一安排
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
	if err := f.appliedEntries(ctx, tx); err != nil {
		return err
	}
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
	if err := f.results(ctx, tx, revisions); err != nil {
		return err
	}
	return f.changedExits(ctx, tx)
}

// employment 只核对雇佣归属及当前安排。
func (f *retentionBatch) employment(ctx context.Context, tx *ent.Tx, ids []int64) error {
	jobs, err := tx.HcmPerEmployment.Query().Where(j.TenantID(f.tenant), j.IDIn(ids...)).All(ctx)
	if err != nil {
		return err
	}
	f.jobs = retentionIndex(jobs, func(v *ent.HcmPerEmployment) int64 { return v.ID })
	if err = f.holders(ctx, tx, jobs); err != nil {
		return err
	}
	// 取消只用于验证原窗口能否解除，不作为新截止。
	cuts, err := tx.HcmPerExitCurrent.Query().Where(e.TenantID(f.tenant), e.EmploymentIDIn(ids...), e.Or(e.ClosedAtIsNil(), e.State("CANCELLED"))).All(ctx)
	if err != nil {
		return err
	}
	f.exits = currentExits(cuts)
	return nil
}

// holders 不加载姓名和备注，工作所属档案及其并入过的主档一次取齐。
func (f *retentionBatch) holders(ctx context.Context, tx *ent.Tx, jobs []*ent.HcmPerEmployment) error {
	people := make([]int64, 0, len(jobs))
	for _, job := range jobs {
		people = append(people, job.PersonID)
	}
	roots, err := mergedRoots(ctx, tx, f.tenant, people)
	if err != nil {
		return err
	}
	for _, ids := range roots {
		people = append(people, ids...)
	}
	// 主体键只用来核对用途归属。
	persons, err := tx.HcmPerPerson.Query().Where(p.TenantID(f.tenant), p.IDIn(people...)).Select(p.FieldID, p.FieldPersonKey).All(ctx)
	if err != nil {
		return err
	}
	f.people, f.roots = retentionIndex(persons, func(v *ent.HcmPerPerson) int64 { return v.ID }), roots
	return nil
}

// work 以当前确认结果和真实工作末日交叉校验，未确认逾期先封闭停删。
func (f *retentionBatch) work(v *ent.HcmPerRetention, doc *ent.HcmPerDocket, id int64, clock per.RetentionClock) PurgeDecision {
	job := f.jobs[id]
	if job == nil || job.EmployerKey != *v.CompanyKey || !f.owns(job, doc, *v.SubjectKey) {
		return PurgePending
	}
	cut, exists := f.exits[id]
	f.revisedWindow(v, cut)
	if !exists || cut != nil && cut.State == "CANCELLED" && cut.ClosedAt != nil {
		return f.workingUntil(v, job.ValidUntil, clock.Zone)
	}
	// 迟到确认、改期、撤销要在每次交付或清除前重新取数。
	if !retentionCut(cut, v.BookID, job.ValidFrom) || !f.authorized(cut) {
		return PurgePending
	}
	if cut.State == "PENDING" {
		return f.pendingExit(v, job, cut, clock.Zone)
	}
	return f.confirmed(v, job, cut, clock)
}

// confirmed 确认后的六个月期限必须以实际收权和雇佣结束为依据。
func (f *retentionBatch) confirmed(v *ent.HcmPerRetention, job *ent.HcmPerEmployment, cut *ent.HcmPerExitCurrent, clock per.RetentionClock) PurgeDecision {
	if cut.State != "CONFIRMED" || cut.CutAt == nil || cut.CutKey == nil || *cut.CutKey == "" || job.ValidUntil == nil || !job.ValidUntil.Equal(cut.LastDay.AddDate(0, 0, 1)) {
		return PurgePending
	}
	due, err := clock.Work(cut.LastDay.Format(time.DateOnly), per.ExitCorrection{})
	return f.deadline(v, due, err)
}

// owns 资料归属与原工作不一致时不能认作新资料。
func (f *retentionBatch) owns(job *ent.HcmPerEmployment, doc *ent.HcmPerDocket, subject string) bool {
	holder := f.holder(job, subject)
	if holder == 0 || doc == nil {
		return holder != 0
	}
	return doc.EmploymentID != nil && *doc.EmploymentID == job.ID && doc.PersonID != nil && *doc.PersonID == holder
}

// holder 合并期间换的资料以主档登记，用途主体可以是工作所属档案，也可以是它并入过的主档。
func (f *retentionBatch) holder(job *ent.HcmPerEmployment, subject string) int64 {
	for _, id := range append([]int64{job.PersonID}, f.roots[job.PersonID]...) {
		if person := f.people[id]; person != nil && person.PersonKey == subject {
			return id
		}
	}
	return 0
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

// pendingExit 原工作止日和新批准末日分别核对。未到当地截止，停权回执本来就可为空。
func (f *retentionBatch) pendingExit(v *ent.HcmPerRetention, job *ent.HcmPerEmployment, cut *ent.HcmPerExitCurrent, zone string) PurgeDecision {
	plan := per.ExitSchedule{Tenant: uint32(cut.TenantID), Employment: job.EmploymentNo, State: cut.State, LastDay: cut.LastDay.Format(time.DateOnly), Zone: zone}
	status, err := plan.At(f.at)
	if err != nil || status.OffRoster {
		return PurgePending
	}
	if v.UseUntil == nil || status.Cutoff.Before(*v.UseUntil) {
		v.UseUntil = &status.Cutoff
	}
	return f.workingUntil(v, job.ValidUntil, zone)
}

// workingUntil 固定期限工作在止日当地零点前仍有效，届时无确认结果则封闭待核。
func (f *retentionBatch) workingUntil(v *ent.HcmPerRetention, until *time.Time, zone string) PurgeDecision {
	if until == nil {
		return PurgeKeep
	}
	at, err := orgclock.Start(until.Format(time.DateOnly), zone)
	if err != nil || !f.at.Before(at) {
		return PurgePending
	}
	if v.UseUntil == nil || at.Before(*v.UseUntil) {
		v.UseUntil = &at
	}
	return PurgeKeep
}

// retentionCut 先核当前安排归属，实际停权只在到达截止并确认后核实。
func retentionCut(cut *ent.HcmPerExitCurrent, book int64, start time.Time) bool {
	return cut != nil && cut.BookID == book && !cut.LastDay.Before(start)
}

// approvedExit 原受理与安排所据批准有可能不是同一修订。
func approvedExit(rev, approval *ent.HcmRevision, book int64) bool {
	return rev != nil && approval != nil && rev.BookID == book && approval.BookID == book && rev.FormKey == "exit" &&
		rev.AcceptNo != nil && rev.ApprovalState == "APPROVED" && approval.ApprovalState == "APPROVED"
}

// appliedEntries 正式入职只回填人员号时，按同一入职修订批量核对唯一工作和执行回执。
func (f *retentionBatch) appliedEntries(ctx context.Context, tx *ent.Tx) error {
	var ids []int64
	for _, d := range f.dockets {
		if d != nil && d.Kind == "ENTRY" && d.Stage == "APPLIED" && d.PersonID != nil && d.EmploymentID == nil {
			ids = append(ids, d.RevisionID)
		}
	}
	if len(ids) == 0 {
		return nil
	}
	jobs, err := tx.HcmPerEmployment.Query().Where(j.TenantID(f.tenant), j.RevisionIDIn(ids...)).
		Select(j.FieldID, j.FieldPersonID, j.FieldRevisionID, j.FieldEmployerKey, j.FieldOriginBookID).All(ctx)
	if err != nil {
		return err
	}
	// 仅对同一批准修订已实际执行的入职单补全本次内存投影。
	if err = f.results(ctx, tx, ids); err != nil {
		return err
	}
	f.matchEntryJobs(retentionIndex(jobs, func(v *ent.HcmPerEmployment) int64 { return v.RevisionID }))
	return nil
}

// matchEntryJobs 多工作、跨人、错账套或缺少成功执行凭据时均不建立关联。
func (f *retentionBatch) matchEntryJobs(jobs map[int64]*ent.HcmPerEmployment) {
	for _, d := range f.dockets {
		if d == nil || d.EmploymentID != nil || d.Kind != "ENTRY" || d.Stage != "APPLIED" || d.PersonID == nil {
			continue
		}
		job, exec := jobs[d.RevisionID], f.executions[d.RevisionID]
		if job == nil || job.PersonID != *d.PersonID || job.EmployerKey != d.CompanyKey || job.OriginBookID != d.BookID {
			continue
		}
		// 后续仍须按工作核定当前人员归属、停权和离职终态。
		if exec != nil && exec.BookID == d.BookID && exec.HandlerCode == "PER_ENTRY" && exec.State == "APPLIED" && exec.FinishedAt != nil {
			d.EmploymentID = &job.ID
		}
	}
}
