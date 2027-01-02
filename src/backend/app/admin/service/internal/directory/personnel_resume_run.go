// 后台接着办一张单据：先按原确认人的身份办，条件不符才登记受阻，数据库故障一律留给下一轮。
package directory

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	api "go-wind-admin/api/gen/go/hcm/service/v1"
	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/data/ent"
	h "go-wind-admin/app/admin/service/internal/data/ent/hcmevent"
	e "go-wind-admin/app/admin/service/internal/data/ent/hcmexecution"
	"go-wind-admin/app/admin/service/internal/flow"
	"go-wind-admin/app/admin/service/internal/orgfacts"
	"go-wind-admin/app/admin/service/internal/perlog"
	"go-wind-admin/app/admin/service/internal/perstore"
	"go-wind-admin/app/admin/service/internal/roles"
	"go-wind-admin/app/admin/service/internal/scopeproof"
)

// resumeLimit 单张最长处理时间，一张卡住不能用掉整轮。
const resumeLimit = 15 * time.Second

// resumeEvent 系统接着办理的事件类型，也作执行身份。
const resumeEvent = "PER_RESUME"

// errResumeSettled 取到锁以后发现已经有人办完或正在办，本次什么也不做。
var errResumeSettled = errors.New("单据已有结果或正在办理")

// errResumeUnknown 外部处理方还不能确定结果，整笔回滚，只记核对时间。
var errResumeUnknown = errors.New("原指令结果仍未知")

// resumeRun 一张单据的一次核对，各步各用自己的事务。
type resumeRun struct {
	db       *ent.Client                  // 主库
	open     func(uint32, int64) Workflow // 按企业和账套取得资料仓储
	task     *resumeTask                  // 领取的单据
	started  bool                         // 本次刚登记的尝试，不用再等一分钟
	external bool                         // 结果由外部处理方掌握，只能查询
	ready    bool                         // 上一个事务已经取到锁并核过名单
	undone   bool                         // 上一个事务确实已经回滚
	state    string                       // 已经提交的执行状态，没有动过为空
	cause    error                        // 转受阻的原因类别
}

// run 每单一个追踪号，崩溃、超时和故障都不影响后面的单据。
func (v *resumeRun) run(ctx context.Context) (settled bool, err error) {
	ctx, err = perlog.Begin(ctx, "PERSONNEL")
	if err != nil {
		return false, err
	}
	// 意外崩溃只影响这一张，排到后面下一轮再办。
	defer func() {
		if recover() != nil {
			settled, err = false, perlog.ErrPanic
			_ = perlog.RecordCase(ctx, "PANIC", v.task.caseID, err)
			err = errors.Join(err, v.postpone(ctx))
		}
	}()
	unit, cancel := context.WithTimeout(ctx, resumeLimit)
	defer cancel()
	err = v.execute(unit)
	// 停机时事务已回滚，不再写任何内容，重启后重新领取。
	if ctx.Err() != nil && err != nil {
		return false, ctx.Err()
	}
	return v.report(ctx, err)
}

// report 每单只记一条带单号的结果，不写错误原文。
func (v *resumeRun) report(ctx context.Context, err error) (bool, error) {
	id := v.task.caseID
	switch {
	// 别人已经办了，不算本次办成，也不算失败。
	case errors.Is(err, errResumeSettled):
		return false, perlog.Record(ctx, "OK", nil)
	case errors.Is(err, errResumeUnknown):
		return false, errors.Join(v.postpone(ctx), perlog.RecordCase(ctx, "RETRY", id, nil))
	case err != nil:
		_ = perlog.RecordCase(ctx, deliveryOutcome(err), id, err)
		return false, errors.Join(err, v.postpone(ctx))
	case v.state == "BLOCKED":
		return true, perlog.RecordCase(ctx, "REFUSED", id, v.cause)
	}
	return true, perlog.RecordCase(ctx, "OK", id, nil)
}

// postpone 只推后核对次序，不改状态和版本，受理时间照旧，下一轮仍会领取。
func (v *resumeRun) postpone(ctx context.Context) error {
	row := v.task.row
	return v.db.HcmExecution.Update().Where(e.ID(row.ID), e.Version(row.Version), e.State(row.State)).
		SetLastCheckedAt(time.Now().UTC()).SetUpdatedAt(row.UpdatedAt).Exec(ctx)
}

// execute 改期续办还没登记的先登记，再和其他单据一样接着办完。
func (v *resumeRun) execute(ctx context.Context) error {
	if v.task.date != nil {
		if err := v.attempt(ctx, v.register, v.reject); err != nil || v.state != "CHECKING" {
			return err
		}
		if err := v.reload(ctx); err != nil {
			return err
		}
	}
	return v.attempt(ctx, v.finish, v.block)
}

// reload 登记提交后按新的执行版本和命令继续。中途停机的由下一轮按普通中断接上。
func (v *resumeRun) reload(ctx context.Context) error {
	// 只按编号重读这一张。
	rows, err := v.db.HcmExecution.Query().Where(e.ID(v.task.row.ID)).All(ctx)
	if err != nil {
		return err
	}
	tasks, err := resumeReader{ctx, v.db}.stalled(rows)
	if err != nil {
		return err
	}
	// 读不到登记说明已被别人处理，不再继续。
	if len(tasks) != 1 {
		return errResumeSettled
	}
	v.task, v.started = tasks[0], true
	return nil
}

// attempt 条件不符并且原事务确实回滚了，才另起一笔登记受阻。取锁期间的冲突和提交结果不明都留给下一轮。
func (v *resumeRun) attempt(ctx context.Context, act, refuse func(*workSession) error) error {
	err := v.commit(ctx, act)
	if err == nil || !v.ready || !v.undone || v.external || ctx.Err() != nil || !resumeRefused(err) {
		return err
	}
	if fault := v.commit(ctx, refuse); fault != nil {
		return errors.Join(err, fault)
	}
	v.cause = err
	return nil
}

// commit 一步一个事务，取锁、重查和办理都在里面。
func (v *resumeRun) commit(ctx context.Context, act func(*workSession) error) error {
	v.state, v.ready = "", false
	try := roles.AttemptTransaction(ctx, v.db, func(tx *ent.Tx) error {
		x, err := v.begin(ctx, tx)
		if err != nil {
			return err
		}
		v.ready = true
		return act(x)
	})
	v.undone = try.RolledBack
	return try.Err
}

// begin 锁的范围和次序与页面办理相同，另加原确认人的账号。取到锁后再查一次是否仍要处理。
func (v *resumeRun) begin(ctx context.Context, tx *ent.Tx) (*workSession, error) {
	row := v.task.row
	scope := &data.PERApprovalScope{Tenant: row.TenantID, Book: row.BookID, Case: v.task.caseID}
	guard, err := roles.LockPersonnelJob(ctx, tx, row, v.related(scope))
	if err != nil {
		return nil, err
	}
	if err = checkPersonnelLock(scope.Lock(ctx, tx)); err != nil {
		return nil, err
	}
	// 时刻在取到锁以后再读，等锁的时间也算在内。
	now, err := roles.CurrentTime(ctx, tx, uint32(row.TenantID))
	if err != nil {
		return nil, err
	}
	if err = v.recheck(ctx, tx, now); err != nil {
		return nil, err
	}
	return v.session(ctx, tx, roles.AccountSnapshot{Now: now, Guard: guard})
}

// recheck 页面或别的实例先办了，状态和版本就会变，本次不再动它。
func (v *resumeRun) recheck(ctx context.Context, tx *ent.Tx, now time.Time) error {
	row := v.task.row
	ok, err := v.due(tx.Client(), now).Where(e.ID(row.ID), e.Version(row.Version)).Exist(ctx)
	if err == nil && !ok {
		return errResumeSettled
	}
	return err
}

// due 锁内用领取时的同一组条件重查，本次刚登记的不用再等一分钟。
func (v *resumeRun) due(db *ent.Client, now time.Time) *ent.HcmExecutionQuery {
	if v.task.date != nil {
		return datedExecutions(db, now)
	}
	if v.started {
		now = now.Add(resumeWait)
	}
	return stalledExecutions(db, now)
}

// related 原确认人的账号也要锁住，核对期间不能停用或收回授权。
func (v *resumeRun) related(scope *data.PERApprovalScope) func(context.Context, *ent.Tx) ([]uint32, error) {
	find := approvalSubjects(scope)
	return func(ctx context.Context, tx *ent.Tx) ([]uint32, error) {
		ids, err := find(ctx, tx)
		return append(ids, resumeAccount(v.task.key)), err
	}
}

// resumeAccount 从原命令的固定身份格式取账号，格式不符时为零，不会锁到别人。
func resumeAccount(key string) uint32 {
	var user, member uint32
	var binding int64
	if n, err := fmt.Sscanf(key, "u:%d:m:%d:b:%d", &user, &member, &binding); err != nil || n != 3 {
		return 0
	}
	return user
}

// session 名单和授权当场重读，办理身份只用原确认人，后台没有自己的权限。
func (v *resumeRun) session(ctx context.Context, tx *ent.Tx, at roles.AccountSnapshot) (*workSession, error) {
	row, w := v.task.row, v.open(uint32(v.task.row.TenantID), v.task.row.BookID)
	// 事务里的办理身份只有账套、账号和成员，没有选账、登录代次和管理资格。
	actor := roles.Actor{TenantID: uint32(row.TenantID), BookID: row.BookID, UserID: resumeAccount(v.task.key), MembershipID: v.task.signer.MemberID}
	x := &workSession{ctx: ctx, Editor: roles.Editor{Actor: actor, Tx: tx, AccountSnapshot: at}, approvalViews: w.ApprovalViews, profileStore: w.ProfileStore}
	var err error
	k := scopeproof.Key{TenantID: actor.TenantID, BookID: actor.BookID, At: at.Now}
	if x.team, err = scopeproof.SystemTeamAt(ctx, tx.Client(), k); err != nil {
		return nil, err
	}
	x.me = v.signer(x.team)
	return x, x.loadFlow()
}

// signer 账号、成员、绑定和本人都没变才沿用现有授权。已停用或换绑的只留原身份作记录，一项授权也没有，只能转受阻。
func (v *resumeRun) signer(team scopeproof.Team) *scopeproof.Colleague {
	a, user := v.task.signer, resumeAccount(v.task.key)
	if m := team.Members[a.MemberID]; m != nil && m.UserID == user && workActor(m) == a {
		return m
	}
	return &scopeproof.Colleague{UserID: user, MembershipID: a.MemberID, BindingID: a.BindingID, Person: a.PersonKey}
}

// finish 沿用原命令和原尝试号办完，不新登记命令。外部处理方掌握结果的只查询，绝不再派发。
func (v *resumeRun) finish(x *workSession) error {
	t, err := x.executionTicket(v.task.caseID)
	if err != nil {
		return err
	}
	// 正式环境没有外部处理方，直接按本地资料接着办。
	p, _ := x.ctx.Value(entryProcessorKey{}).(EntryProcessor)
	if p != nil && t.body.Issued == nil && t.body.Term == nil {
		t.processor, v.external = p, true
		return v.verify(t)
	}
	if err = t.sealedStore(); err != nil {
		return err
	}
	// 与页面派发的第二步同一段核对，授权、材料和编制都当场重查。
	d := &entryDelivery{caseID: v.task.caseID, command: v.task.command, state: t.current}
	if d.auto, err = t.resumedDate(v.task.command); err != nil {
		return err
	}
	out, err := t.sendAttempt(d)
	return v.note(x, out, err)
}

// sealedStore 正式发单的入职和合并档案要核对密封资料。密钥没有登记是装配问题，不能当成单据办不了。
func (t *entryExecution) sealedStore() error {
	if t.profileStore.Keys == nil && (t.body.Issued != nil || t.body.Term != nil) {
		return data.ErrPERDependency
	}
	return nil
}

// block 没有生效又不能接着办时，按原编号核实后登记受阻，操作人仍记原确认人。
func (v *resumeRun) block(x *workSession) error {
	t, err := x.executionTicket(v.task.caseID)
	if err != nil {
		return err
	}
	return v.verify(t)
}

// verify 与页面“查询结果”走同一条核实路径，只是沿用原命令，不新登记一条。
func (v *resumeRun) verify(t *entryExecution) error {
	if err := t.loadRegistered("CHECK"); err != nil {
		return err
	}
	if _, err := t.registeredStep(&api.PersonnelApprovalAction{Action: "CHECK"}, false); err != nil {
		return err
	}
	out, err := t.registeredReceipt(v.task.command, "CHECK")
	// 结果未知时不留新记录，原单保持核对中。
	if err == nil && out.Execution == "CHECKING" {
		return errResumeUnknown
	}
	return v.note(t.workSession, out, err)
}

// register 改期已经落实但续办没有登记，沿用批准后那条登记路径补上，请求号不变。
func (v *resumeRun) register(x *workSession) error {
	t, err := x.executionTicket(v.task.caseID)
	if err != nil {
		return err
	}
	if err = t.sealedStore(); err != nil {
		return err
	}
	t.auto = v.task.date
	// 已经有人登记过的返回空，本次不再动它。
	d, err := t.dispatchDate()
	if err != nil {
		return err
	}
	if d == nil {
		return errResumeSettled
	}
	v.task.command = d.command
	return v.note(x, t.receipt(), nil)
}

// reject 续办条件不符，用同一个请求号登记受阻，处理人在工作台恢复或终止。
func (v *resumeRun) reject(x *workSession) error {
	t, err := x.executionTicket(v.task.caseID)
	if err != nil {
		return err
	}
	if err = t.loadRegistered("BLOCK"); err != nil {
		return err
	}
	t.defaultCause(v.task.date.visit)
	req := x.dateRequest(v.task.date)
	out, err := t.blockDispatch(req)
	if err != nil {
		return err
	}
	// 刚登记的命令按同一请求号取回，供事件引用。
	if v.task.command, err = x.prior(req); err != nil {
		return err
	}
	return v.note(x, out, nil)
}

// note 办理结果照常记在原确认人名下，另留一条事件说明这一步是系统接着办的。同一命令只留一条。
func (v *resumeRun) note(x *workSession, out *api.PersonnelApprovalReceipt, err error) error {
	if err != nil {
		return err
	}
	v.state = out.Execution
	cmd := v.task.command
	ok, err := x.Tx.HcmEvent.Query().Where(h.TenantID(cmd.TenantID), h.CommandID(cmd.ID), h.EventCode(resumeEvent)).Exist(x.ctx)
	if err != nil || ok {
		return err
	}
	return resumeNote(x, cmd, out.Issue)
}

// resumeNote 只写说明和触发时间，受阻时带上登记的原因类别。
func resumeNote(x *workSession, cmd *ent.HcmCommand, issue string) error {
	detail, err := json.Marshal(map[string]any{"note": "系统接着办理", "triggered": x.Now})
	if err != nil {
		return err
	}
	row := x.Tx.HcmEvent.Create().SetTenantID(cmd.TenantID).SetBookID(x.Actor.BookID).SetCommandID(cmd.ID).SetTraceID(workflowTrace(x.ctx)).
		SetEventCode(resumeEvent).SetActorKey(cmd.ActorKey).SetExecutorKey(resumeEvent).SetObjectKey(cmd.ObjectKey).SetOutcome("COMPLETED").SetDetails(detail)
	if issue != "" {
		row.SetReasonCode(issue)
	}
	return row.Exec(x.ctx)
}

// resumedDate 原命令确实是某次改期批准后的续办，才还原当时的查验依据，否则按普通到岗确认处理。
func (t *entryExecution) resumedDate(cmd *ent.HcmCommand) (*dateContinuation, error) {
	dates, err := resumeReader{t.ctx, t.Tx.Client()}.dated([]*ent.HcmExecution{t.execution})
	if err != nil || len(dates) != 1 {
		return nil, err
	}
	a := dates[0].date
	req := t.dateRequest(a)
	// 请求号、内容、操作人和单据任何一项对不上都不当作续办。
	if cmd.RequestKey != req.RequestKey || cmd.RequestDigest != req.Digest || cmd.ActorKey != req.ActorKey || cmd.ActionCode != req.ActionCode || cmd.ObjectKey != req.ObjectKey {
		return nil, nil
	}
	return a, nil
}

// resumeRefused 只把明确的业务拒绝当作条件不符。数据库、网络和不认识的错误都不能证明单据办不了。
func resumeRefused(err error) bool {
	var rule flow.BizException
	if errors.As(err, &rule) || ent.IsConstraintError(err) || ent.IsNotFound(err) {
		return true
	}
	for _, cause := range []error{ErrConflict, ErrForbidden, ErrInvalid, ErrNotFound, roles.ErrConflict, roles.ErrForbidden, roles.ErrInvalid, roles.ErrNotFound,
		orgfacts.ErrInvalid, orgfacts.ErrMissing, orgfacts.ErrConflict, orgfacts.ErrForbidden, perstore.ErrDutyMissing, ErrNameReviewersMissing} {
		if errors.Is(err, cause) {
			return true
		}
	}
	return false
}
