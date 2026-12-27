// 按企业、用途和旧钥版本分批重封，默认只读计数，显式开关才写且可续跑。
package main

import (
	"context"
	"log"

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
}

// resealRun 是一次分批重封的完整上下文。
type resealRun struct {
	ctx    context.Context   // 命令上下文。
	repo   data.SecretRepo   // 正式装配后的密钥仓储。
	scope  maintKeyScope     // 已核范围和操作人。
	target resealTarget      // 批次和游标。
	actor  maintActor        // 已核操作人。
	io     maintIO           // 输出和受控环境。
	db     *localdb.Database // 日志与连接来源。
}

// resealBuilder 汇总读取和校验重封输入所需的命令环境。
type resealBuilder struct {
	ctx context.Context   // 命令上下文。
	db  *localdb.Database // 启动连接池。
	io  maintIO           // 输出和受控环境。
}

// resealQuery 描述一批待重封库内件的查询条件。
type resealQuery struct {
	db      *ent.Client     // 隔离客户端。
	edition data.KeyEdition // 企业、用途和旧版本。
	after   int64           // 主键下界。
	limit   int             // 单批上限。
}

// target 校验并构造维护范围、批次和续跑游标。
func (in keyResealInput) target() (resealTarget, error) {
	op := maintOperator{Username: in.Username, BookID: in.BookID, RequestKey: in.RequestKey}
	scope, err := maintKeyScopeOf(op, in.TenantID, in.Item, in.OldVersion)
	if err != nil || in.AfterID < 0 {
		return resealTarget{}, errMaintInput
	}
	batch := in.BatchSize
	if batch == 0 {
		batch = defaultResealBatch
	}
	// 单批必须落在有界范围内，防止一次占用过久。
	if batch < 1 || batch > maxResealBatch {
		return resealTarget{}, errMaintInput
	}
	return resealTarget{Scope: scope, Batch: batch, AfterID: in.AfterID}, nil
}

// keyReseal 正式入口执行一个可续跑批次后退出，不监听端口。
func keyReseal(ctx context.Context, db *localdb.Database) error {
	return runKeyReseal(ctx, db, maintStdio())
}

// runKeyReseal 默认只读列出待重封数量；显式开关才调用既有 Reseal。
func runKeyReseal(ctx context.Context, db *localdb.Database, io maintIO) error {
	log.Print("【人事-密钥重封】请求={}")
	builder := resealBuilder{ctx: ctx, db: db, io: io}
	run, err := builder.build()
	if err != nil {
		return err
	}
	receipt, err := run.process()
	if err != nil {
		return err
	}
	return writeMaintJSON(io.Out, receipt)
}

// build 读取输入、核身份和密钥设施后构造本轮上下文。
func (b resealBuilder) build() (resealRun, error) {
	target, err := b.readTarget()
	if err != nil {
		return resealRun{}, err
	}
	actor, err := maintLoginScope(b.ctx, b.db, target.Scope, b.io)
	if err != nil {
		return resealRun{}, errMaintAuth
	}
	// 密钥设施缺失即停办，不能把缺钥当作无待处理。
	repo, err := b.openRepo(target)
	if err != nil {
		return resealRun{}, errMaintGate
	}
	run := resealRun{ctx: viewer.NewSystemViewerContext(b.ctx), repo: repo, scope: target.Scope,
		target: target, actor: actor, io: b.io, db: b.db}
	return run, nil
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
	if err = r.execute(pending.Inline, &receipt); err != nil {
		return keyResealReceipt{}, errMaintGate
	}
	return receipt, nil
}

// execute 登记准备历史后处理一个批次，再登记完成结果。
func (r resealRun) execute(pending int, receipt *keyResealReceipt) error {
	if r.record("STARTED", pending, 0) != nil {
		return errMaintGate
	}
	query := resealQuery{db: r.db.Client, edition: r.scope.Edition, after: r.target.AfterID, limit: r.target.Batch}
	rows, err := query.fetch(r.ctx)
	if err != nil {
		return errMaintGate
	}
	next, count, err := resealRows(r.ctx, r.repo, r.scope.Edition, rows)
	if err != nil {
		return errMaintGate
	}
	// 完成与否只看处理后的库内真实剩余，跳过的更早旧版行如实计为剩余。
	receipt.Resealed, receipt.NextAfterID = count, next
	remaining, err := r.remaining()
	if err != nil {
		return errMaintGate
	}
	receipt.Remaining, receipt.Done = remaining, remaining == 0
	return r.record("COMPLETED", pending, count)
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

// record 只登记范围、绑定和数量，不写任何密钥材料。
func (r resealRun) record(outcome string, pending, processed int) error {
	ev := maintEvent{TenantID: r.scope.Edition.Tenant, BookID: r.actor.BookID, RequestKey: r.scope.Operator.RequestKey,
		Action: "PER_RESEAL", ObjectKey: maintKeyObject(r.scope.Edition), Outcome: outcome, Actor: r.actor,
		Details: maintEventDetails{BindingID: r.actor.BindingID, Item: r.scope.Edition.Item, Version: r.scope.Edition.Version,
			Pending: pending, Processed: processed}}
	return recordMaintEvent(r.ctx, r.db.Client, ev)
}
