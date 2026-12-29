// 接受已获权的实际待入职单。各表均在同一事务按主键批读，禁止以客户端标签认定已送审。
package directory

import (
	"context"
	"time"

	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/data/ent"
	b "go-wind-admin/app/admin/service/internal/data/ent/hcmbook"
	c "go-wind-admin/app/admin/service/internal/data/ent/hcmcase"
	exec "go-wind-admin/app/admin/service/internal/data/ent/hcmexecution"
	d "go-wind-admin/app/admin/service/internal/data/ent/hcmperdocket"
	effect "go-wind-admin/app/admin/service/internal/data/ent/hcmpereffect"
	person "go-wind-admin/app/admin/service/internal/data/ent/hcmperperson"
	rev "go-wind-admin/app/admin/service/internal/data/ent/hcmrevision"
	task "go-wind-admin/app/admin/service/internal/data/ent/hcmtask"
	"go-wind-admin/app/admin/service/internal/roles"
)

// pendingRecords 限当次选账范围和日名册已授权原单，只保存办理标识及状态。
type pendingRecords struct {
	planDays     map[int64]string            // 各原修订已落实的新入职日
	ctx          context.Context             // 原事务
	db           *ent.Client                 // 锁内主库
	tenant, book int64                       // 本次企业和受理账
	zone         *time.Location              // 提交日所属账套时区
	dockets      map[int64]*ent.HcmPerDocket // 实际在办
	cases        map[int64]*ent.HcmCase      // 当前原单
	revisions    map[int64]*ent.HcmRevision  // 当前送审修订
	tasks        map[int64]*ent.HcmTask      // 唯一现行任务
	executions   map[int64]*ent.HcmExecution // 正式执行进度
	persons      map[int64]*ent.HcmPerPerson // 已归根的当前档案
	ids          []int64                     // 本批待核修订
}

// projectPending 与实际段分开取证，直到核过两类行的资料权才允许汇总。
func projectPending(ctx context.Context, db *ent.Client, rows []DailyAssignment, marks map[string]string) error {
	q := rows[0].Request
	x := pendingRecords{ctx: ctx, db: db, tenant: q.Tenant, book: q.Book}
	ids := make([]int64, len(rows))
	for n, r := range rows {
		ids[n] = r.Work.ID
	}
	if err := x.load(ids); err != nil {
		return err
	}
	// 任一受理行在查询时已被替代，应整体重新查询，不继续沿用旧页。
	for i := range rows {
		r := &rows[i]
		mark, err := x.project(r)
		if err != nil {
			return err
		}
		marks[dailyIdentity(r.Work)] = mark
	}
	return nil
}

// load 提交时间是时刻，须按原账套当地日计入待入职。
func (x *pendingRecords) load(ids []int64) error {
	book, err := x.db.HcmBook.Query().Where(b.TenantID(x.tenant), b.ID(x.book), b.Status("ENABLED")).Only(x.ctx)
	if err != nil {
		return err
	}
	if book.TimeZone == "" {
		return roles.ErrConflict
	}
	if x.zone, err = time.LoadLocation(book.TimeZone); err != nil {
		return roles.ErrConflict
	}
	if err = x.originals(ids); err != nil {
		return err
	}
	// 仅凭人员单据仍不能推定送审或到岗。
	for _, step := range []func() error{x.submitted, x.activeTasks, x.execution} {
		if err = step(); err != nil {
			return err
		}
	}
	return nil
}

// originals 不读申请正文、备注和证件，仅核主体、门店和当前修订。
func (x *pendingRecords) originals(ids []int64) error {
	rows, err := x.db.HcmPerDocket.Query().Where(d.TenantID(x.tenant), d.BookID(x.book), d.IDIn(ids...), d.Kind("ENTRY"), d.EmploymentIDIsNil()).
		Select(d.FieldID, d.FieldVersion, d.FieldRevisionID, d.FieldCaseID, d.FieldSubjectKey, d.FieldPersonID, d.FieldCompanyKey, d.FieldOrgID, d.FieldEffectiveOn, d.FieldStage).All(x.ctx)
	if err != nil {
		return err
	}
	var cases, people []int64
	x.dockets = map[int64]*ent.HcmPerDocket{}
	// 只收当前同账单据，正式档案按核准关联读取。
	for _, v := range rows {
		x.dockets[v.ID] = v
		cases = append(cases, v.CaseID)
		x.ids = append(x.ids, v.RevisionID)
		if v.PersonID != nil {
			people = append(people, *v.PersonID)
		}
	}
	if len(cases) == 0 {
		return roles.ErrConflict
	}
	return x.parents(cases, people)
}

// parents 通过审批主表核对业务种类、公司和当前版。旧人员键不能替换已归根主体。
func (x *pendingRecords) parents(ids, people []int64) error {
	rows, err := x.db.HcmCase.Query().Where(c.TenantID(x.tenant), c.BookID(x.book), c.BusinessCode("PER"), c.IDIn(ids...)).All(x.ctx)
	if err != nil {
		return err
	}
	x.cases = map[int64]*ent.HcmCase{}
	for _, v := range rows {
		x.cases[v.ID] = v
	}
	return x.roots(people)
}

// roots 保留人必须和当时正式档案同根。
func (x *pendingRecords) roots(people []int64) error {
	if len(people) == 0 {
		return nil
	}
	// 合并归属须先由在办单的核实流程调整。
	roots, err := x.db.HcmPerPerson.Query().Where(person.TenantID(x.tenant), person.IDIn(people...), person.State("ACTIVE"), person.CanonicalIDIsNil()).
		Select(person.FieldID, person.FieldVersion, person.FieldPersonKey, person.FieldDisplayName).All(x.ctx)
	if err != nil {
		return err
	}
	x.persons = map[int64]*ent.HcmPerPerson{}
	for _, v := range roots {
		x.persons[v.ID] = v
	}
	return nil
}

// submitted 只读实际提交过的入职修订，不从审批标题或业务内容取进度。
func (x *pendingRecords) submitted() error {
	rows, err := x.db.HcmRevision.Query().Where(rev.TenantID(x.tenant), rev.BookID(x.book), rev.IDIn(x.ids...), rev.FormKey("entry"),
		rev.SubmittedAtNotNil(), rev.SubmitterBindingIDNotNil(), rev.AcceptNoNotNil()).
		Select(rev.FieldID, rev.FieldCaseID, rev.FieldRevisionNo, rev.FieldVersion, rev.FieldApprovalState, rev.FieldCurrentStep, rev.FieldSubmittedAt, rev.FieldBusinessDate).All(x.ctx)
	if err != nil {
		return err
	}
	x.revisions = map[int64]*ent.HcmRevision{}
	for _, v := range rows {
		x.revisions[v.ID] = v
	}
	return nil
}

// activeTasks 新审批步骤的候选池以同代次待办为准，不能借另一份任务表示在审。
func (x *pendingRecords) activeTasks() error {
	rows, err := x.db.HcmTask.Query().Where(task.TenantID(x.tenant), task.BookID(x.book), task.RevisionIDIn(x.ids...), task.StateIn("OPEN", "BLOCKED"), task.PoolMode(true)).
		Select(task.FieldID, task.FieldRevisionID, task.FieldStepNo, task.FieldGeneration, task.FieldState, task.FieldVersion).All(x.ctx)
	if err != nil {
		return err
	}
	x.tasks = map[int64]*ent.HcmTask{}
	for _, v := range rows {
		if x.tasks[v.RevisionID] != nil {
			return roles.ErrConflict
		}
		x.tasks[v.RevisionID] = v
	}
	return nil
}

// execution 已生效的原件与正式雇佣不得重复入册，执行在查不能视为失败。
func (x *pendingRecords) execution() error {
	used, err := x.db.HcmPerEffect.Query().Where(effect.TenantID(x.tenant), effect.RevisionIDIn(x.ids...)).Exist(x.ctx)
	if err != nil {
		return err
	}
	if used {
		return roles.ErrConflict
	}
	rows, err := x.db.HcmExecution.Query().Where(exec.TenantID(x.tenant), exec.BookID(x.book), exec.RevisionIDIn(x.ids...)).
		Select(exec.FieldID, exec.FieldTenantID, exec.FieldBookID, exec.FieldInputDigest, exec.FieldRevisionID, exec.FieldVersion, exec.FieldState).All(x.ctx)
	if err != nil {
		return err
	}
	return x.pendingPlans(rows)
}

// pendingPlans 不能以一条正在执行的指令覆盖另一条已生效结果。
func (x *pendingRecords) pendingPlans(rows []*ent.HcmExecution) error {
	x.executions = map[int64]*ent.HcmExecution{}
	for _, v := range rows {
		if x.executions[v.RevisionID] != nil {
			return roles.ErrConflict
		}
		x.executions[v.RevisionID] = v
	}
	// 名册获权后与入职列表采用同一代指令，不能信任上游附带的日期。
	var err error
	x.planDays, err = data.EntryPlanDays(x.ctx, x.db, rows)
	return err
}
