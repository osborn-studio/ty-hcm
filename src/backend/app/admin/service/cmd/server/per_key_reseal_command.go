// 按企业、用途和旧钥版本分批重封，默认只读计数，显式开关才写且可续跑。
package main

import (
	"context"
	"log"

	"go-wind-admin/app/admin/service/internal/cleanup"
	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/data/ent"
	s "go-wind-admin/app/admin/service/internal/data/ent/hcmpersecret"
	"go-wind-admin/app/admin/service/internal/localdb"
	"go-wind-admin/pkg/entgo/viewer"
)

const (
	defaultResealBatch = 50  // 默认单批上限。
	maxResealBatch     = 200 // 单批硬上限，避免长时间占用。
)

// keyResealInput 是分批重封的受控文件内容。
type keyResealInput struct {
	Username   string `json:"username"`                 // 平台登录名。
	BookID     int64  `json:"bookId,string"`            // 待核选账。
	RequestKey string `json:"requestKey"`               // 本轮请求号。
	TenantID   int64  `json:"tenantId,string"`          // 企业。
	Item       string `json:"item"`                     // 资料用途。
	OldVersion int32  `json:"oldVersion"`               // 旧密钥版本。
	BatchSize  int    `json:"batchSize,omitempty"`      // 单批上限，缺省 50。
	AfterID    int64  `json:"afterId,omitempty,string"` // 续跑游标，缺省从头重扫。
}

// keyResealReceipt 回报本次范围、待核数量和实际处理批次。
type keyResealReceipt struct {
	Executed    bool                   `json:"executed"`           // 是否进入了写路径。
	TenantID    int64                  `json:"tenantId,string"`    // 企业。
	Item        string                 `json:"item"`               // 资料用途。
	OldVersion  int32                  `json:"oldVersion"`         // 旧密钥版本。
	Pending     data.RetirementBlocked `json:"pending"`            // 与退钥同口径的阻断计数。
	Resealed    int                    `json:"resealed"`           // 本次重封数量。
	Remaining   int                    `json:"remaining"`          // 处理后的真实剩余待重封库内件。
	NextAfterID int64                  `json:"nextAfterId,string"` // 下一批续跑游标。
	Done        bool                   `json:"done"`               // 本范围是否已无待重封库内件。
}

// resealRow 是单批重封所需的最小定位和行版本。
type resealRow struct {
	ID      int64  // 密文行。
	UID     string // 不可变编号。
	Version int64  // 当前行版本。
}

// resealTarget 是已校验的范围和批次参数。
type resealTarget struct {
	Scope   maintKeyScope // 平台身份和旧钥范围。
	Batch   int           // 单批上限。
	AfterID int64         // 续跑游标。
	Digest  string        // 本次请求内容摘要。
}

// resealRun 是一次分批重封的完整上下文。
type resealRun struct {
	ctx     context.Context   // 命令上下文。
	repo    data.SecretRepo   // 正式装配后的密钥仓储。
	scope   maintKeyScope     // 已核范围和操作人。
	target  resealTarget      // 批次和游标。
	actor   maintActor        // 已核操作人。
	io      maintIO           // 输出和受控环境。
	db      *localdb.Database // 日志与连接来源。
	history maintRequestLog   // 同请求已有历史。
}

// resealBuilder 汇总读取和校验重封输入所需的命令环境。
type resealBuilder struct {
	ctx context.Context   // 命令上下文。
	db  *localdb.Database // 启动连接池。
	io  maintIO           // 输出和受控环境。
}

// resealCall 是请求锁内一次重封调用的已核操作人、目标、历史和输出。
type resealCall struct {
	actor   maintActor      // 已核操作人。
	target  resealTarget    // 批次和游标。
	history maintRequestLog // 同请求已有历史。
	io      maintIO         // 输出和受控环境。
}

// request 固定重封请求的企业、账套、动作和请求号，供加锁和读取历史共用。
func (c resealCall) request() maintRequestScope {
	return maintRequestScope{TenantID: c.target.Scope.Edition.Tenant, BookID: c.actor.BookID,
		Action: maintResealAction, RequestKey: c.target.Scope.Operator.RequestKey}
}

// resealQuery 描述一批待重封库内件的查询条件。
type resealQuery struct {
	db      *ent.Client     // 隔离客户端。
	edition data.KeyEdition // 企业、用途和旧版本。
	after   int64           // 主键下界。
	limit   int             // 单批上限。
}

// target 校验并构造维护范围、批次、续跑游标和请求摘要。
func (in keyResealInput) target() (resealTarget, error) {
	op := maintOperator{Username: in.Username, BookID: in.BookID, RequestKey: in.RequestKey}
	scope, err := maintKeyScopeOf(op, in.TenantID, in.Item, in.OldVersion)
	if err != nil || in.AfterID < 0 {
		return resealTarget{}, errMaintInput
	}
	batch, err := resealBatch(in.BatchSize)
	if err != nil {
		return resealTarget{}, errMaintInput
	}
	digest, err := maintDigest(in)
	if err != nil {
		return resealTarget{}, errMaintInput
	}
	return resealTarget{Scope: scope, Batch: batch, AfterID: in.AfterID, Digest: digest}, nil
}

// resealBatch 规范单批上限，缺省 50，硬上限 200。
func resealBatch(raw int) (int, error) {
	batch := raw
	if batch == 0 {
		batch = defaultResealBatch
	}
	// 单批必须落在有界范围内，防止一次占用过久。
	if batch < 1 || batch > maxResealBatch {
		return 0, errMaintInput
	}
	return batch, nil
}

// keyReseal 正式入口执行一个可续跑批次后退出，不监听端口。
func keyReseal(ctx context.Context, db *localdb.Database) error {
	return runKeyReseal(ctx, db, maintStdio())
}

// runKeyReseal 核对登录后在请求锁内决定只读回执、原结果回放、续跑或拒绝。
func runKeyReseal(ctx context.Context, db *localdb.Database, io maintIO) error {
	log.Print("【人事-密钥重封】请求={}")
	builder := resealBuilder{ctx: ctx, db: db, io: io}
	target, err := builder.readTarget()
	if err != nil {
		return err
	}
	actor, err := maintLoginScope(ctx, db, target.Scope, io)
	if err != nil {
		return errMaintAuth
	}
	// 同一请求号在事务锁内串行，并发重跑只处理和登记一次。
	receipt, err := builder.locked(resealCall{actor: actor, target: target, io: io})
	if err != nil {
		return err
	}
	return writeMaintJSON(io.Out, receipt)
}

// locked 在请求事务锁内读取同请求历史并回放或续跑，返回前提交锁事务。
func (b resealBuilder) locked(call resealCall) (keyResealReceipt, error) {
	lock, err := lockMaintRequest(b.ctx, b.db, call.request())
	if err != nil {
		return keyResealReceipt{}, err
	}
	defer cleanup.Finish(lock.Rollback)
	// 同请求号换了内容在此直接拒绝，不触碰密钥和数据行。
	call.history, err = loadMaintRequest(b.ctx, b.db.Client, call.request(), call.target.Digest)
	if err != nil {
		return keyResealReceipt{}, err
	}
	receipt, err := b.runLocked(call)
	if err != nil {
		return keyResealReceipt{}, err
	}
	// 提交即释放锁，此后同号重跑只回放原结果。
	if err = lock.Commit(); err != nil {
		return keyResealReceipt{}, errMaintGate
	}
	return receipt, nil
}

// runLocked 在已取得的请求锁内回放完成结果或执行一次续跑。
func (b resealBuilder) runLocked(call resealCall) (keyResealReceipt, error) {
	if done := call.history.completed(); done != nil {
		return resealCompletedReceipt(done, call.target)
	}
	// 密钥设施缺失即停办，不能把缺钥当作无待处理。
	repo, err := b.openRepo(call.target)
	if err != nil {
		return keyResealReceipt{}, errMaintGate
	}
	run := resealRun{ctx: viewer.NewSystemViewerContext(b.ctx), repo: repo, scope: call.target.Scope,
		target: call.target, actor: call.actor, io: call.io, db: b.db, history: call.history}
	return run.process()
}

// resealCompletedReceipt 从完成历史还原原回执，重放不再读取密钥或数据行。
func resealCompletedReceipt(row *ent.HcmEvent, target resealTarget) (keyResealReceipt, error) {
	detail, err := maintDetailsOf(row)
	if err != nil {
		return keyResealReceipt{}, errMaintGate
	}
	receipt := keyResealReceipt{Executed: true, TenantID: target.Scope.Edition.Tenant, Item: target.Scope.Edition.Item,
		OldVersion: target.Scope.Edition.Version, Resealed: detail.Processed, Remaining: detail.Remaining,
		NextAfterID: detail.NextAfterID, Done: detail.Done}
	if detail.PendingBlock != nil {
		receipt.Pending = *detail.PendingBlock
		return receipt, nil
	}
	// 兼容旧历史只登记待重封数量的回执。
	receipt.Pending.Inline = detail.Pending
	return receipt, nil
}

// readTarget 读取并校验维护范围、批次和游标。
func (b resealBuilder) readTarget() (resealTarget, error) {
	var in keyResealInput
	if b.db == nil || readMaintJSON(b.io.Env("PLAT_PER_RESEAL_FILE"), &in) != nil {
		return resealTarget{}, errMaintInput
	}
	target, err := in.target()
	if err != nil {
		return resealTarget{}, errMaintInput
	}
	return target, nil
}

// openRepo 只按当前企业装载密钥设施并装配正式任务提供方。
func (b resealBuilder) openRepo(target resealTarget) (data.SecretRepo, error) {
	keys, err := loadMaintKeys(b.io.Env("PLAT_PER_KEYS_FILE"))
	if err != nil {
		return data.SecretRepo{}, errMaintGate
	}
	return maintSecretRepo(b.db, keys, target.Scope.Edition.Tenant)
}

// process 先取待核计数，再按显式开关决定只回报或处理一批。
func (r resealRun) process() (keyResealReceipt, error) {
	pending, err := r.repo.PendingCounts(r.ctx, r.scope.Edition)
	if err != nil {
		return keyResealReceipt{}, errMaintGate
	}
	receipt := keyResealReceipt{TenantID: r.scope.Edition.Tenant, Item: r.scope.Edition.Item, OldVersion: r.scope.Edition.Version,
		Pending: pending, Remaining: pending.Inline, NextAfterID: r.target.AfterID, Done: pending.Inline == 0, Executed: maintExecute(r.io.Env)}
	// 默认或没有待重封库内件时不进入写路径。
	if !receipt.Executed || pending.Inline == 0 {
		return receipt, nil
	}
	if err = r.execute(pending, &receipt); err != nil {
		return keyResealReceipt{}, errMaintGate
	}
	return receipt, nil
}

// execute 续跑已有请求或新建开始历史，处理一个批次并登记累计进度。
func (r resealRun) execute(pending data.RetirementBlocked, receipt *keyResealReceipt) error {
	started, prior, err := r.start(pending)
	if err != nil {
		return errMaintGate
	}
	// 续跑沿用首次请求的盘点口径和已完成数量。
	if prior.PendingBlock != nil {
		receipt.Pending = *prior.PendingBlock
	}
	if err = r.advance(started, prior, receipt); err != nil {
		return errMaintGate
	}
	return r.finish(started, prior, *receipt)
}

// advance 处理游标之后的一个批次，批中失败时把已处理数量写回开始历史。
func (r resealRun) advance(started int64, prior maintEventDetails, receipt *keyResealReceipt) error {
	query := resealQuery{db: r.db.Client, edition: r.scope.Edition, after: r.target.AfterID, limit: r.target.Batch}
	rows, err := query.fetch(r.ctx)
	if err != nil {
		return errMaintGate
	}
	next, count, err := resealRows(r.ctx, r.repo, r.scope.Edition, rows)
	if err != nil {
		r.saveProgress(started, prior, count)
		return errMaintGate
	}
	// 完成与否只看处理后的库内真实剩余，跳过的更早旧版行如实计为剩余。
	receipt.Resealed, receipt.NextAfterID = prior.Processed+count, next
	remaining, err := r.remaining()
	if err != nil {
		return errMaintGate
	}
	receipt.Remaining, receipt.Done = remaining, remaining == 0
	return nil
}

// start 复用已有开始历史或登记开始事件，返回事件编号和上次进度。
func (r resealRun) start(pending data.RetirementBlocked) (int64, maintEventDetails, error) {
	if row := r.history.started(); row != nil {
		detail, err := maintDetailsOf(row)
		if err != nil {
			return 0, maintEventDetails{}, errMaintGate
		}
		return row.ID, detail, nil
	}
	detail := maintEventDetails{BindingID: r.actor.BindingID, RequestDigest: r.target.Digest, Item: r.scope.Edition.Item,
		Version: r.scope.Edition.Version, Pending: pending.Inline, PendingBlock: &pending}
	id, err := createMaintEvent(r.ctx, r.db.Client, r.event("STARTED", detail))
	if err != nil {
		return 0, maintEventDetails{}, errMaintGate
	}
	return id, detail, nil
}

// event 组装当前请求的一条最小化维护历史。
func (r resealRun) event(outcome string, detail maintEventDetails) maintEvent {
	return maintEvent{TenantID: r.scope.Edition.Tenant, BookID: r.actor.BookID, RequestKey: r.scope.Operator.RequestKey,
		Action: maintResealAction, ObjectKey: maintKeyObject(r.scope.Edition), Outcome: outcome, Actor: r.actor, Details: detail}
}

// saveProgress 在批中失败时保留已处理数量，供同请求续跑如实累计。
func (r resealRun) saveProgress(id int64, prior maintEventDetails, added int) {
	detail := prior
	detail.Processed += added
	_ = updateMaintEventDetails(r.ctx, r.db.Client, id, detail)
}

// finish 更新开始进度并登记完成回执，供同号重放直接返回原结果。
func (r resealRun) finish(id int64, prior maintEventDetails, receipt keyResealReceipt) error {
	progress := prior
	progress.Processed = receipt.Resealed
	progress.Remaining, progress.NextAfterID, progress.Done = receipt.Remaining, receipt.NextAfterID, receipt.Done
	if updateMaintEventDetails(r.ctx, r.db.Client, id, progress) != nil {
		return errMaintGate
	}
	detail := maintEventDetails{BindingID: r.actor.BindingID, RequestDigest: r.target.Digest, Item: r.scope.Edition.Item,
		Version: r.scope.Edition.Version, Pending: receipt.Pending.Inline, PendingBlock: &receipt.Pending,
		Processed: receipt.Resealed, Remaining: receipt.Remaining, NextAfterID: receipt.NextAfterID, Done: receipt.Done}
	return recordMaintEvent(r.ctx, r.db.Client, r.event("COMPLETED", detail))
}

// remaining 按与待重封同一条件统计库内真实剩余旧版行，不受游标影响。
func (r resealRun) remaining() (int, error) {
	n, err := r.db.Client.HcmPerSecret.Query().Where(s.TenantID(r.scope.Edition.Tenant), s.Item(r.scope.Edition.Item),
		s.KeyVersion(r.scope.Edition.Version), s.EraseState("OPEN"), s.CipherNotNil(), s.ObjectKeyIsNil()).Count(r.ctx)
	if err != nil {
		return 0, errMaintGate
	}
	return n, nil
}

// fetch 按主键顺序取旧版可重封的库内密文定位，不读取密文和原文。
func (q resealQuery) fetch(ctx context.Context) ([]resealRow, error) {
	values, err := q.db.HcmPerSecret.Query().Where(s.TenantID(q.edition.Tenant), s.Item(q.edition.Item), s.KeyVersion(q.edition.Version),
		s.EraseState("OPEN"), s.CipherNotNil(), s.ObjectKeyIsNil(), s.IDGT(q.after)).
		Order(ent.Asc(s.FieldID)).Limit(q.limit).Select(s.FieldID, s.FieldUID, s.FieldVersion).All(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]resealRow, 0, len(values))
	for _, v := range values {
		// 逐件只保留重新取行版本所需定位。
		out = append(out, resealRow{ID: v.ID, UID: v.UID, Version: v.Version})
	}
	return out, nil
}

// resealRows 逐件调用既有 Reseal，每件单独提交，失败保留已完成进度。
func resealRows(ctx context.Context, repo data.SecretRepo, e data.KeyEdition, rows []resealRow) (int64, int, error) {
	var next int64
	var count int
	for _, row := range rows {
		ref := data.SecretRef{Tenant: e.Tenant, ID: row.ID, UID: row.UID, Item: e.Item, Version: row.Version}
		// 单件失败立即停止，已提交件由原版本过滤自动跳过。
		if _, err := repo.Reseal(ctx, ref, e.Version); err != nil {
			return next, count, err
		}
		next, count = row.ID, count+1
	}
	return next, count, nil
}
