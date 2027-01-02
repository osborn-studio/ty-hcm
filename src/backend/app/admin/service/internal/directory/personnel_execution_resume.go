// 到岗、改期后的到岗和合并档案，已经受理却没有结果的由后台按原编号核对，没生效的接着办完。
package directory

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"

	"entgo.io/ent/dialect/sql"

	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/data/ent"
	c "go-wind-admin/app/admin/service/internal/data/ent/hcmcommand"
	e "go-wind-admin/app/admin/service/internal/data/ent/hcmexecution"
	ev "go-wind-admin/app/admin/service/internal/data/ent/hcmperevidence"
	i "go-wind-admin/app/admin/service/internal/data/ent/hcmperinstruction"
	r "go-wind-admin/app/admin/service/internal/data/ent/hcmrevision"
	"go-wind-admin/app/admin/service/internal/flow"
	"go-wind-admin/app/admin/service/internal/roles"
)

// resumeBatch 单轮每类最多领取的单数，余下留给下一轮。
const resumeBatch = 20

// resumeWait 受理满一分钟仍没有结果才接手，不和页面上正在进行的办理相撞。
const resumeWait = time.Minute

// resumeAttempted 只接手有本次尝试登记的入职单和合并单。没有登记的旧单查不到原确认人，只能在页面上处理。
const resumeAttempted = `EXISTS (SELECT FROM hcm_revision v JOIN hcm_per_evidence p
    ON p.tenant_id=v.tenant_id AND p.book_id=v.book_id AND p.revision_id=v.id
  WHERE v.tenant_id=hcm_execution.tenant_id AND v.book_id=hcm_execution.book_id AND v.id=hcm_execution.revision_id
    AND (v.form_key='entry' OR v.form_key='resolution' AND v.payload->'Term'->>'value'='MERGE')
    AND p.edition=hcm_execution.attempt_no AND starts_with(p.event_key,concat('ATTEMPT-',hcm_execution.id,'-')))`

// resumeDated 查验人提出的改期已经落实、却还没有登记过续办，两个时刻另按参数传入。
// 指令上的最早执行时刻仍是改期前的，所以新日期只看有效日，按账套所在地的日历算。
const resumeDated = `EXISTS (SELECT FROM hcm_per_instruction n JOIN hcm_book z ON z.tenant_id=n.tenant_id AND z.id=n.book_id
    JOIN hcm_execution a ON a.tenant_id=n.tenant_id AND a.book_id=n.book_id AND a.id=n.amend_id
    JOIN hcm_revision v ON v.tenant_id=a.tenant_id AND v.book_id=a.book_id AND v.id=a.revision_id
  WHERE n.tenant_id=hcm_execution.tenant_id AND n.book_id=hcm_execution.book_id AND n.execution_id=hcm_execution.id
    AND n.sealed_at IS NULL AND n.current_block_id IS NULL AND a.state='APPLIED' AND jsonb_typeof(v.payload->'DateVisit')='object'
    AND NOT EXISTS (SELECT FROM hcm_command k WHERE k.tenant_id=n.tenant_id AND k.book_id=n.book_id
      AND k.request_key=concat('date-auto-',n.amend_id))`

// resumeUndecided 有人正在申请取消的不接手，等双方先处理完。
const resumeUndecided = `NOT EXISTS (SELECT FROM hcm_per_decision w WHERE w.tenant_id=hcm_execution.tenant_id
    AND w.book_id=hcm_execution.book_id AND w.execution_id=hcm_execution.id AND w.state='WAITING')`

// PersonnelResume 后台接着办的装配，没有登录人，只提供与页面相同的资料仓储。
type PersonnelResume struct {
	Open func(tenant uint32, book int64) Workflow // 按企业和账套取得资料仓储
}

// resumeTask 一张要核对的单据。除执行行以外的内容都是受理时就固定的。
type resumeTask struct {
	row     *ent.HcmExecution // 领取时的执行行，锁内按版本重查
	caseID  int64             // 原单
	signer  flow.Actor        // 当时的确认人
	key     string            // 确认人在原命令里的身份，含账号
	command *ent.HcmCommand   // 原确认命令，改期续办还没登记时为空
	date    *dateContinuation // 还没登记的改期续办，其余为空
}

// Run 定时入口：每单各用自己的事务，单份失败不影响其余，返回本轮有了明确结果的单数。
func (p PersonnelResume) Run(ctx context.Context, db *ent.Client) (int, error) {
	if db == nil || p.Open == nil {
		return 0, roles.ErrInvalid
	}
	// 各台机器的时钟可能不一致，是否满一分钟只看数据库时刻。
	at, err := data.EntryExpiryNow(ctx, db)
	if errors.Is(err, roles.ErrNotFound) {
		return 0, nil
	}
	if err != nil {
		return 0, err
	}
	tasks, err := dueResumes(ctx, db, at)
	if err != nil {
		return 0, err
	}
	return p.work(ctx, db, tasks)
}

// work 停机后不再领取下一单，已经提交的照常计数。
func (p PersonnelResume) work(ctx context.Context, db *ent.Client, tasks []*resumeTask) (int, error) {
	var failures []error
	done := 0
	for _, task := range tasks {
		if err := ctx.Err(); err != nil {
			return done, errors.Join(append(failures, err)...)
		}
		settled, err := (&resumeRun{db: db, open: p.Open, task: task}).run(ctx)
		if settled {
			done++
		}
		// 错误里只带执行编号，原文不进日志。
		if err != nil {
			failures = append(failures, fmt.Errorf("执行 %d: %w", task.row.ID, err))
		}
	}
	return done, errors.Join(failures...)
}

// stalledExecutions 已经登记尝试、满一分钟仍在核对的执行。正在终止的不接手。
func stalledExecutions(db *ent.Client, at time.Time) *ent.HcmExecutionQuery {
	return db.HcmExecution.Query().Where(e.State("CHECKING"), e.AttemptNoGT(0), e.TerminateCommandIDIsNil(), e.UpdatedAtLTE(at.Add(-resumeWait)),
		func(s *sql.Selector) { s.Where(sql.ExprP(resumeAttempted)) })
}

// datedExecutions 改期已经落实、续办一步也没有登记的执行。
func datedExecutions(db *ent.Client, at time.Time) *ent.HcmExecutionQuery {
	return db.HcmExecution.Query().Where(e.State("READY"), e.AttemptNo(0), e.TerminateCommandIDIsNil(), e.IssueCodeIsNil(),
		func(s *sql.Selector) { s.Where(sql.And(datedOrder(at), sql.ExprP(resumeUndecided))) })
}

// datedOrder 新日期已到、改期落实满一分钟才算中断，正在进行的续办不抢。
func datedOrder(at time.Time) *sql.Predicate {
	return sql.P(func(b *sql.Builder) {
		b.WriteString(resumeDated).WriteString(" AND n.effective_day<=(").Arg(at).WriteString("::timestamptz AT TIME ZONE z.time_zone)::date")
		b.WriteString(" AND a.finished_at<=").Arg(at.Add(-resumeWait)).WriteString(")")
	})
}

// resumeReader 一轮里批量读取受理依据，不逐单查库。
type resumeReader struct {
	ctx context.Context // 本轮或当前事务
	db  *ent.Client     // 主库或当前事务
}

// dueResumes 两类中断各取一批。改期后还没登记的排在后面，先把已经登记的办完。
func dueResumes(ctx context.Context, db *ent.Client, at time.Time) ([]*resumeTask, error) {
	q := resumeReader{ctx, db}
	stalled, err := q.batch(stalledExecutions(db, at), q.stalled)
	if err != nil {
		return nil, err
	}
	dated, err := q.batch(datedExecutions(db, at), q.dated)
	return append(stalled, dated...), err
}

// batch 没有中断的单据时只查一次，不再读受理依据。
func (q resumeReader) batch(query *ent.HcmExecutionQuery, read func([]*ent.HcmExecution) ([]*resumeTask, error)) ([]*resumeTask, error) {
	rows, err := q.page(query)
	if err != nil || len(rows) == 0 {
		return nil, err
	}
	return read(rows)
}

// page 从没核对过的排在前面，其余按上次核对的先后轮流，一张办不了的单据不会一直挡住后面的。
func (q resumeReader) page(rows *ent.HcmExecutionQuery) ([]*ent.HcmExecution, error) {
	return rows.Order(e.ByLastCheckedAt(sql.OrderNullsFirst()), ent.Asc(e.FieldID)).Limit(resumeBatch).All(q.ctx)
}

// stalled 一次查出这批单据的尝试登记、原确认命令和单号。
func (q resumeReader) stalled(rows []*ent.HcmExecution) ([]*resumeTask, error) {
	proofs, commands, err := q.accepted(rows)
	if err != nil {
		return nil, err
	}
	// 单号取自执行对应的修订。
	cases, err := q.revisions(rows)
	if err != nil {
		return nil, err
	}
	var out []*resumeTask
	for _, row := range rows {
		// 命令和登记对不上的不猜，留给页面处理。
		if proof, rev := proofs[row.ID], cases[row.RevisionID]; proof != nil && rev != nil && commands[proof.CommandID] != nil {
			out = append(out, stalledTask(row, rev.CaseID, proof, commands[proof.CommandID]))
		}
	}
	return out, nil
}

// stalledTask 确认人以登记为准，账号取自原命令里的身份。
func stalledTask(row *ent.HcmExecution, id int64, proof *ent.HcmPerEvidence, cmd *ent.HcmCommand) *resumeTask {
	signer := flow.Actor{MemberID: uint32(proof.MemberID), BindingID: proof.BindingID, PersonKey: proof.ActorKey}
	return &resumeTask{row: row, caseID: id, signer: signer, key: cmd.ActorKey, command: cmd}
}

// accepted 当前尝试的登记和登记时的原确认命令。
func (q resumeReader) accepted(rows []*ent.HcmExecution) (map[int64]*ent.HcmPerEvidence, map[int64]*ent.HcmCommand, error) {
	proofs, err := q.proofs(rows)
	if err != nil {
		return nil, nil, err
	}
	commands, err := q.commands(proofs)
	return proofs, commands, err
}

// proofs 每个执行只取当前尝试号的那一份登记。
func (q resumeReader) proofs(rows []*ent.HcmExecution) (map[int64]*ent.HcmPerEvidence, error) {
	byRevision := map[int64]*ent.HcmExecution{}
	for _, row := range rows {
		byRevision[row.RevisionID] = row
	}
	proofs, err := q.db.HcmPerEvidence.Query().Where(ev.RevisionIDIn(slices.Collect(maps.Keys(byRevision))...), ev.EventKeyHasPrefix("ATTEMPT-")).All(q.ctx)
	out := map[int64]*ent.HcmPerEvidence{}
	for _, p := range proofs {
		row := byRevision[p.RevisionID]
		// 一份修订只有一个执行，仍按执行编号核对，防止借用别的登记。
		if p.TenantID == row.TenantID && p.Edition == int64(row.AttemptNo) && strings.HasPrefix(p.EventKey, fmt.Sprintf("ATTEMPT-%d-", row.ID)) {
			out[row.ID] = p
		}
	}
	return out, err
}

// commands 批量取登记时的原确认命令。
func (q resumeReader) commands(proofs map[int64]*ent.HcmPerEvidence) (map[int64]*ent.HcmCommand, error) {
	ids := make([]int64, 0, len(proofs))
	for _, p := range proofs {
		ids = append(ids, p.CommandID)
	}
	// 一次取回整批命令。
	rows, err := q.db.HcmCommand.Query().Where(c.IDIn(ids...)).All(q.ctx)
	out := map[int64]*ent.HcmCommand{}
	for _, cmd := range rows {
		out[cmd.ID] = cmd
	}
	return out, err
}

// revisions 批量取执行对应的修订。
func (q resumeReader) revisions(rows []*ent.HcmExecution) (map[int64]*ent.HcmRevision, error) {
	ids := make([]int64, 0, len(rows))
	for _, row := range rows {
		ids = append(ids, row.RevisionID)
	}
	// 一次取回整批修订。
	revisions, err := q.db.HcmRevision.Query().Where(r.IDIn(ids...)).All(q.ctx)
	out := map[int64]*ent.HcmRevision{}
	for _, rev := range revisions {
		out[rev.ID] = rev
	}
	return out, err
}

// dated 一次查出这批原单的改期查验依据和单号，都齐了才接手。
func (q resumeReader) dated(rows []*ent.HcmExecution) ([]*resumeTask, error) {
	dates, err := q.dates(rows)
	if err != nil {
		return nil, err
	}
	cases, err := q.revisions(rows)
	if err != nil {
		return nil, err
	}
	var out []*resumeTask
	for _, row := range rows {
		// 缺任何一项都不接手，仍等到岗确认。
		date, rev := dates[row.ID], cases[row.RevisionID]
		if date == nil || rev == nil {
			continue
		}
		date.root = rev.CaseID
		out = append(out, &resumeTask{row: row, caseID: rev.CaseID, signer: date.visit.Signer, key: date.visit.ActorKey, date: date})
	}
	return out, nil
}

// dates 按原执行编号给出改期时冻结的查验依据。
func (q resumeReader) dates(rows []*ent.HcmExecution) (map[int64]*dateContinuation, error) {
	amends, origin, err := q.amends(rows)
	if err != nil {
		return nil, err
	}
	// 查验依据冻结在改期那张单里。
	revisions, err := q.revisions(amends)
	out := map[int64]*dateContinuation{}
	for _, a := range amends {
		if date := resumeVisit(revisions[a.RevisionID], a.ID); date != nil {
			out[origin[a.ID]] = date
		}
	}
	return out, err
}

// amends 取还有效的新指令所依据的改期执行，并给出各自对应的原执行编号。
func (q resumeReader) amends(rows []*ent.HcmExecution) ([]*ent.HcmExecution, map[int64]int64, error) {
	ids := make([]int64, 0, len(rows))
	for _, row := range rows {
		ids = append(ids, row.ID)
	}
	orders, err := q.db.HcmPerInstruction.Query().Where(i.ExecutionIDIn(ids...), i.SealedAtIsNil(), i.AmendIDNotNil()).All(q.ctx)
	if err != nil {
		return nil, nil, err
	}
	// 一次改期只对应一张原单。
	origin := map[int64]int64{}
	for _, v := range orders {
		origin[*v.AmendID] = v.ExecutionID
	}
	amends, err := q.db.HcmExecution.Query().Where(e.IDIn(slices.Collect(maps.Keys(origin))...)).All(q.ctx)
	return amends, origin, err
}

// resumeVisit 只有查验人提出的改期才带查验依据，经办人提出的没有，仍等到岗确认。
func resumeVisit(rev *ent.HcmRevision, amend int64) *dateContinuation {
	var body struct{ DateVisit *dateVisit } // 改期申请里冻结的查验依据
	if rev == nil || json.Unmarshal(rev.Payload, &body) != nil || body.DateVisit == nil {
		return nil
	}
	return &dateContinuation{visit: *body.DateVisit, revision: rev.ID, amend: amend}
}
