// 离职到期停权：后台任务、逾期批准和确认前补查共用同一处理器，核实与写入同事务。
package directory

import (
	"context"
	"errors"
	"fmt"
	"log"
	"math"
	"time"

	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/data/ent"
	ev "go-wind-admin/app/admin/service/internal/data/ent/hcmevent"
	d "go-wind-admin/app/admin/service/internal/data/ent/hcmperdelivery"
	k "go-wind-admin/app/admin/service/internal/data/ent/hcmperdocket"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperemployment"
	c "go-wind-admin/app/admin/service/internal/data/ent/hcmperexitcurrent"
	"go-wind-admin/app/admin/service/internal/grantbasis"
	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/app/admin/service/internal/perstore"
	"go-wind-admin/app/admin/service/internal/roles"
)

// exitCutBatch 单轮最多领取的到期停权意图数，余下留给下一轮。
const exitCutBatch = 100

// RunDueExitCuts 定时入口：逐份在各自事务执行，单份失败不影响其余，返回实际停权份数。
func RunDueExitCuts(ctx context.Context, db *ent.Client, at time.Time) (int, error) {
	if db == nil || at.IsZero() {
		return 0, roles.ErrInvalid
	}
	// 先区分未验收企业，告警不占用正常企业的处理额度。
	due := dueExitCuts(db, at)
	blocked, err := due.Clone().Where(grantbasis.Inventory(false)).Exist(ctx)
	if err != nil {
		return 0, err
	}
	done, err := currentCutPage(db).scan(ctx, db, due.Where(grantbasis.Inventory(true)))
	if blocked {
		return done, errors.Join(ErrExitInventory, err)
	}
	return done, err
}

// runCutBatch 每项只按提交回执计数，所有失败一起交给调度入口记录。
func (p *cutPage) runCutBatch(ctx context.Context, db *ent.Client, tasks []*ent.HcmPerDelivery) (int, error) {
	var failures []error
	done := 0
	for _, task := range tasks {
		if err := ctx.Err(); err != nil {
			return done, errors.Join(append(failures, err)...)
		}
		cut, err := runExitCutTask(ctx, db, task)
		p.after = task.ID
		// 提交未明时不能按事务回调的结果计数。
		if err != nil {
			failures = append(failures, fmt.Errorf("停权意图 %d: %w", task.ID, err))
		} else if cut {
			done++
		}
	}
	// 最后一页可能因其他实例已经提交而缩短或变空。
	if len(tasks) < exitCutBatch {
		p.after = p.end
	}
	return done, errors.Join(failures...)
}

// runExitCutTask 一份意图一个事务，返回本次是否实际停权。
func runExitCutTask(ctx context.Context, db *ent.Client, task *ent.HcmPerDelivery) (bool, error) {
	var cut bool
	attempt := roles.AttemptTransaction(ctx, db, func(tx *ent.Tx) error {
		var e error
		cut, e = RunExitCut(ctx, tx, task)
		return e
	})
	// 只在确知原事务已回滚且凭据本身无法执行时转人工。提交失联不允许二次写入。
	if attempt.RolledBack && errors.Is(attempt.Err, errManualCut) {
		return false, errors.Join(attempt.Err, markManualCut(ctx, db, task))
	}
	return cut && attempt.Err == nil, attempt.Err
}

// dueExitCuts 入队时刻只作粗筛，是否到期由处理器按锁内授权时刻和现行安排重算。
func dueExitCuts(db *ent.Client, at time.Time) *ent.HcmPerDeliveryQuery {
	return db.HcmPerDelivery.Query().Where(d.Kind("EXIT_CUT"), d.State("PENDING"), d.NextAtLTE(at), d.Or(d.LeaseUntilIsNil(), d.LeaseUntilLTE(at)))
}

// RunExitCut 后台入口：系统视图事务内按既有锁序取本人账号、企业、雇佣和原单锁，再用同一处理器执行。
// 返回本次是否实际停权；已成功、已取消的意图只读旧结果，未到期或不合凭据的意图返回冲突。
func RunExitCut(ctx context.Context, tx *ent.Tx, task *ent.HcmPerDelivery) (bool, error) {
	if tx == nil || task == nil {
		return false, roles.ErrInvalid
	}
	if _, err := roles.LockPersonnelJob(ctx, tx, task, (exitCutJob{task: task}).related); err != nil {
		return false, err
	}
	// 授权时刻取企业锁后的数据库时间，不沿用调度带来的时刻。
	now, err := roles.CurrentTime(ctx, tx, uint32(task.TenantID))
	if err != nil {
		return false, err
	}
	return (exitCutRun{ctx: ctx, tx: tx, now: now}).apply(task.ID)
}

// exitCutJob 只保存调度选取的意图，企业和原单都以主库为准。
type exitCutJob struct {
	task *ent.HcmPerDelivery // 调度时的持久任务
}

// related 领取仍属本企业的停权意图并按原单取本人等全部关联账号；是否执行由锁内重查决定，重复调用只读旧结果。
func (j exitCutJob) related(ctx context.Context, tx *ent.Tx) ([]uint32, error) {
	row, err := tx.HcmPerDelivery.Query().Where(d.ID(j.task.ID), d.TenantID(j.task.TenantID), d.Kind("EXIT_CUT")).Only(ctx)
	// 调度之后意图已不存在时不再领取。
	if ent.IsNotFound(err) {
		return nil, roles.ErrConflict
	}
	if err != nil {
		return nil, err
	}
	// 意图必须仍指向一份原单登记。
	if row.RevisionID == nil {
		return nil, errManualCut
	}
	docket, err := (exitCutRun{ctx: ctx, tx: tx}).original(row)
	if err != nil {
		return nil, err
	}
	// 本人、历任经办、审批人及委托双方都按原单的同一顺序取账号锁。
	return (&data.PERApprovalScope{Tenant: row.TenantID, Book: row.BookID, Case: docket.CaseID}).Related(ctx, tx)
}

// exitCutRun 锁内执行一份停权意图，调用方已持有本人账号、企业和原单锁。
type exitCutRun struct {
	ctx context.Context // 当前事务
	tx  *ent.Tx         // 当前事务
	now time.Time       // 锁内授权时刻
}

// apply 返回本次是否实际停权。已成功或已取消的意图不再执行，其余不明状态一律不猜。
func (r exitCutRun) apply(id int64) (bool, error) {
	// 先锁意图行，核对尚无回执且无有效租约。
	task, err := r.lockTask(id)
	if err != nil || task == nil {
		return false, err
	}
	// 后台、逾期批准和实际办理补做共用锁内验收检查。
	if err = requireExitInventory(r.ctx, r.tx, task.TenantID); err != nil {
		return false, err
	}
	return r.execute(task)
}

// execute 仅处理已验收企业锁定的待办。
func (r exitCutRun) execute(task *ent.HcmPerDelivery) (bool, error) {
	// 再锁雇佣、原单和当前安排，意图必须仍是这份工作本代的有效截止。
	docket, cut, err := r.arrangement(task)
	if err != nil {
		return false, err
	}
	job, err := r.employment(docket)
	if err != nil {
		return false, err
	}
	// 以锁内授权时刻和属地次日零点重判到期，不凭旧指令日期。
	if err = r.due(task, cut, job); err != nil {
		return false, err
	}
	// 清退与回执在同一事务，任一步失败整笔回滚。
	if err = r.close(task, r.session(docket, cut, job)); err != nil {
		return false, err
	}
	if err = r.record(task, cut); err != nil {
		return false, err
	}
	return true, nil
}

// close 先撤本份工作的授权，再看是不是最后一份工作，是就结束旧登录。
func (r exitCutRun) close(task *ent.HcmPerDelivery, v *termChange) error {
	if err := r.revoke(task, v); err != nil {
		return err
	}
	return v.endLastLogin()
}

// settleExitCut 当前安排已过截止且尚未停权时，仅由实际写入在账号和企业排他锁内补做并重取安排。
// 预览不调用；已停权或未到期的不处理，不二次停权。
func (v *exitReview) settleExitCut() error {
	if v.cut.CutAt != nil {
		return nil
	}
	status, err := v.arrangement().At(v.Now)
	// 未到期不处理，留给定时入口或之后的办理。
	if err != nil || !status.OffRoster {
		return err
	}
	task, err := v.pendingCut()
	// 没有待执行意图时交给后续凭据核对报出，不在这里猜测。
	if ent.IsNotFound(err) {
		return nil
	}
	if err != nil {
		return err
	}
	done, err := (exitCutRun{ctx: v.ctx, tx: v.Tx, now: v.Now}).apply(task.ID)
	if err != nil || !done {
		return err
	}
	// 停权推进了安排版本，其余核查必须基于停权后的原单和安排。
	return v.lockExit(0)
}

// pendingCut 取当前安排本代的停权意图，状态由处理器在锁内重查。
func (v *exitReview) pendingCut() (*ent.HcmPerDelivery, error) {
	return v.Tx.HcmPerDelivery.Query().Where(d.TenantID(v.cut.TenantID), d.BookID(v.cut.BookID), d.Kind("EXIT_CUT"),
		d.TargetRef(fmt.Sprint(v.cut.EmploymentID)), d.InstructionKey(*v.cut.CutKey)).Only(v.ctx)
}

// lockTask 锁定意图行。终态不重复执行，有效租约仍由原领取人处理，已过期的可接手。
func (r exitCutRun) lockTask(id int64) (*ent.HcmPerDelivery, error) {
	task, err := r.tx.HcmPerDelivery.Query().Where(d.ID(id), d.Kind("EXIT_CUT")).ForUpdate().Only(r.ctx)
	if err != nil {
		return nil, termLookupError(err)
	}
	// 已成功、已取消的意图只读旧结果；其余状态结果未明，先核不猜。
	switch task.State {
	case "SUCCESS", "CANCELLED":
		return nil, nil
	case "PENDING":
	default:
		return nil, roles.ErrConflict
	}
	// 候选查询后租约可能已被续用，以锁内数据库时钟为准。
	if task.LeaseUntil != nil && task.LeaseUntil.After(r.now) {
		return nil, roles.ErrConflict
	}
	// 回执冲突、尝试次数耗尽或未明的无租约尝试只能核实原件。
	if task.Attempt == math.MaxInt32 || task.Attempt != 0 && task.LeaseUntil == nil || task.ReceiptKey != nil || task.ReceiptRef != nil || task.InstructionKey == "" || task.RevisionID == nil {
		return nil, errManualCut
	}
	return task, nil
}

// arrangement 锁雇佣、原单和当前安排，意图必须仍是这份工作当前有效安排的本代截止。
func (r exitCutRun) arrangement(task *ent.HcmPerDelivery) (*ent.HcmPerDocket, *ent.HcmPerExitCurrent, error) {
	docket, err := r.original(task)
	if err != nil {
		return nil, nil, err
	}
	cut, _, err := perstore.LoadExitInterlock(r.ctx, r.tx, docket, 0)
	if err != nil {
		return nil, nil, err
	}
	// 改期、撤销、替代生效后旧意图不再对应当前安排；已停的安排不重复停权。
	if cut == nil || cut.CutKey == nil || *cut.CutKey != task.InstructionKey || cut.RevisionID != *task.RevisionID || cut.State != "PENDING" || cut.CutAt != nil {
		return nil, nil, errManualCut
	}
	page := perstore.ExitPage{ID: cut.ID, Version: cut.Version, Epoch: cut.CutoffEpoch, State: cut.State}
	if _, err = page.Load(r.ctx, r.tx, docket); err != nil {
		return nil, nil, err
	}
	return docket, cut, nil
}

// original 意图对应修订的原单登记；替代获批后登记已按新修订接续为离职原单。
func (r exitCutRun) original(task *ent.HcmPerDelivery) (*ent.HcmPerDocket, error) {
	rows, err := r.tx.HcmPerDocket.Query().Where(k.TenantID(task.TenantID), k.BookID(task.BookID), k.RevisionID(*task.RevisionID), k.Kind("EXIT")).All(r.ctx)
	if err != nil {
		return nil, err
	}
	if len(rows) != 1 {
		return nil, errManualCut
	}
	return rows[0], nil
}

// employment 雇佣行已由原单锁住，这里只取同一工作的雇佣号。
func (r exitCutRun) employment(docket *ent.HcmPerDocket) (*ent.HcmPerEmployment, error) {
	job, err := r.tx.HcmPerEmployment.Query().Where(hcmperemployment.TenantID(docket.TenantID), hcmperemployment.ID(*docket.EmploymentID),
		hcmperemployment.PersonID(*docket.PersonID), hcmperemployment.EmployerKey(docket.CompanyKey)).Only(r.ctx)
	return job, termLookupError(err)
}

// due 以锁内授权时刻和属地次日零点判断；意图登记的截止和摘要只用来核对与现行安排同源。
func (r exitCutRun) due(task *ent.HcmPerDelivery, cut *ent.HcmPerExitCurrent, job *ent.HcmPerEmployment) error {
	book, err := r.tx.HcmBook.Get(r.ctx, cut.BookID)
	if err != nil {
		return err
	}
	s := per.ExitSchedule{Tenant: uint32(cut.TenantID), Employment: job.EmploymentNo, State: cut.State, LastDay: cut.LastDay.Format(time.DateOnly), Zone: book.TimeZone}
	status, err := s.At(r.now)
	if err != nil {
		return err
	}
	// 未到期不领取；旧指令日期与现行截止或摘要不一致时不执行。
	if !status.Cutoff.Equal(task.NextAt) || task.PayloadDigest != exitIntentDigest(cut, task.NextAt) || task.TargetRef != fmt.Sprint(job.ID) {
		return errManualCut
	}
	if r.now.Before(status.Cutoff) {
		return roles.ErrConflict
	}
	return nil
}

// revoke 按来源只撤本份工作的授权和预约，仍有其他工作独立依据的授权保留。
func (r exitCutRun) revoke(task *ent.HcmPerDelivery, v *termChange) error {
	if err := v.collectSources(true); err != nil || v.access == nil {
		return err
	}
	// 复用本代指令受理时的真实命令和同账业务事件，缺证时整笔回滚。
	event, err := r.tx.HcmEvent.Query().Where(ev.TenantID(task.TenantID), ev.BookID(task.BookID), ev.CommandID(task.CommandID)).OnlyID(r.ctx)
	if err != nil {
		return termLookupError(err)
	}
	changes := v.changeLog(task.CommandID, event)
	if err = v.access.clearAccess(changes); err != nil || len(changes.changes) == 0 {
		return err
	}
	return r.tx.HcmPerChange.CreateBulk(changes.changes...).Exec(r.ctx)
}

// session 后台没有登录人，只为复用离职来源的检索与清退，不代表任何办理资格。
func (r exitCutRun) session(docket *ent.HcmPerDocket, cut *ent.HcmPerExitCurrent, job *ent.HcmPerEmployment) *termChange {
	actor := roles.Actor{TenantID: uint32(docket.TenantID), BookID: docket.BookID}
	w := &workSession{ctx: r.ctx, Editor: roles.Editor{Tx: r.tx, Actor: actor, AccountSnapshot: roles.AccountSnapshot{Now: r.now}}}
	row := &ent.HcmRevision{ID: cut.RevisionID, TenantID: docket.TenantID, BookID: docket.BookID, FormKey: "exit"}
	t := &approvalTicket{ticket: &ticket{workSession: w, row: row}, body: approvalPayload{entryPayload: entryPayload{Term: &perstore.TermProof{Axis: "EXIT"}}}}
	q := perstore.Lookup{Tenant: docket.TenantID, Book: docket.BookID, Day: cut.LastDay.AddDate(0, 0, 1)}
	return &termChange{approvalTicket: t, q: q, job: job}
}

// record 实际停权时刻与成功回执同事务保存，安排和意图都只允许推进一次。
func (r exitCutRun) record(task *ent.HcmPerDelivery, cut *ent.HcmPerExitCurrent) error {
	n, err := r.tx.HcmPerExitCurrent.Update().Where(c.ID(cut.ID), c.Version(cut.Version), c.CutoffEpoch(cut.CutoffEpoch), c.State("PENDING"), c.ClosedAtIsNil(), c.CutAtIsNil()).
		SetCutAt(r.now).SetUpdatedAt(r.now).AddVersion(1).Save(r.ctx)
	if err = exitCount(n, []int64{cut.ID}, err); err != nil {
		return err
	}
	// 回执键按意图唯一，回执引用按工作和截止代可回查。
	key, ref := fmt.Sprintf("exit-cut-%d", task.ID), fmt.Sprintf("exit-cut-%d-%d", cut.EmploymentID, cut.CutoffEpoch)
	m, err := r.tx.HcmPerDelivery.Update().Where(d.ID(task.ID), d.Version(task.Version), d.State("PENDING"), d.Attempt(task.Attempt)).
		SetState("SUCCESS").ClearLeaseUntil().AddAttempt(1).SetReceiptKey(key).SetReceiptRef(ref).SetUpdatedAt(r.now).AddVersion(1).Save(r.ctx)
	return exitCount(m, []int64{task.ID}, err)
}

// ErrExitInventory 授权来源尚未完成整企核对，不能接受新的正式离职或执行停权。
var ErrExitInventory = errors.New("企业授权来源清点未验收，暂停离职及停权")

// requireExitInventory 在企业排他锁内重查，记录阻断企业，避免输出当事人信息。
func requireExitInventory(ctx context.Context, tx *ent.Tx, tenant int64) error {
	ok, err := grantbasis.Required(ctx, tx.Client(), tenant)
	if err != nil {
		return err
	}
	if !ok {
		log.Printf("PER_EXIT_INVENTORY tenant=%d %v", tenant, ErrExitInventory)
		return ErrExitInventory
	}
	return nil
}
