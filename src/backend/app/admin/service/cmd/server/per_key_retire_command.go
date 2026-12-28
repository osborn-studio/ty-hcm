// 旧钥退役只在登记任务、库内存量、备份核对和独立核对人都满足后执行。
package main

import (
	"context"
	"log"

	"go-wind-admin/app/admin/service/internal/cleanup"
	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/localdb"
	"go-wind-admin/pkg/entgo/viewer"
)

// backupInput 是独立核对后的库外备份确认，不含任何密钥或备份正文。
type backupInput struct {
	Verified    bool   `json:"verified"`        // 是否已核完可恢复备份与旧写者。
	TenantID    int64  `json:"tenantId,string"` // 核对企业。
	Item        string `json:"item"`            // 核对用途。
	OldVersion  int32  `json:"oldVersion"`      // 核对旧钥版本。
	EvidenceRef string `json:"evidenceRef"`     // 独立核对记录引用。
}

// keyRetireInput 是旧钥退役的受控文件内容。
type keyRetireInput struct {
	Username   string      `json:"username"`        // 平台登录名。
	BookID     int64       `json:"bookId,string"`   // 待核选账。
	RequestKey string      `json:"requestKey"`      // 本轮请求号。
	TenantID   int64       `json:"tenantId,string"` // 企业。
	Item       string      `json:"item"`            // 资料用途。
	OldVersion int32       `json:"oldVersion"`      // 旧密钥版本。
	Backup     backupInput `json:"backup"`          // 独立备份核对确认。
}

// keyRetireReceipt 回报本次退役范围和最终状态，不输出任何密钥材料。
type keyRetireReceipt struct {
	Executed   bool                   `json:"executed"`        // 是否进入了退役路径。
	TenantID   int64                  `json:"tenantId,string"` // 企业。
	Item       string                 `json:"item"`            // 资料用途。
	OldVersion int32                  `json:"oldVersion"`      // 旧密钥版本。
	Pending    data.RetirementBlocked `json:"pending"`         // 退役前盘点口径。
	Retired    bool                   `json:"retired"`         // 该旧钥版本是否已退役，只读回读已有历史时同样为真。
}

// retireRun 是一次退役命令的完整已核上下文。
type retireRun struct {
	ctx     context.Context // 系统视图命令上下文。
	repo    data.SecretRepo // 正式装配后的密钥仓储。
	scope   maintKeyScope   // 平台身份和旧钥范围。
	backup  backupInput     // 独立备份核对确认。
	actor   maintActor      // 已核核对人。
	io      maintIO         // 输出和受控环境。
	db      *ent.Client     // 隔离客户端。
	retired bool            // 已有退役完成历史，只读时据此回读已退役。
}

// retireEnv 汇总构造退役上下文所需的输入。
type retireEnv struct {
	db    *localdb.Database // 启动连接池。
	io    maintIO           // 输出和受控环境。
	input keyRetireInput    // 文件内容。
	scope maintKeyScope     // 已校验范围。
}

// target 校验并构造维护范围。
func (in keyRetireInput) target() (maintKeyScope, error) {
	op := maintOperator{Username: in.Username, BookID: in.BookID, RequestKey: in.RequestKey}
	return maintKeyScopeOf(op, in.TenantID, in.Item, in.OldVersion)
}

// check 核对备份确认必须与本次范围精确一致且已完成。
func (b backupInput) check(e data.KeyEdition) error {
	if !b.Verified || b.TenantID != e.Tenant || b.Item != e.Item || b.OldVersion != e.Version ||
		!maintText(b.EvidenceRef, 64) {
		return errMaintGate
	}
	return nil
}

// keyRetire 正式入口完成核对后退出，不启动 HTTP。
func keyRetire(ctx context.Context, db *localdb.Database) error {
	return runKeyRetire(ctx, db, maintStdio())
}

// runKeyRetire 默认只读盘点；显式开关且独立核对通过后才调用既有 Retire。
func runKeyRetire(ctx context.Context, db *localdb.Database, io maintIO) error {
	log.Print("【人事-旧钥退役】请求={}")
	in, scope, err := readKeyRetire(io)
	if err != nil {
		return errMaintInput
	}
	// 备份确认在连接仓储前核对，不完整的核对不触发任何外部动作。
	if err = in.Backup.check(scope.Edition); err != nil {
		return errMaintGate
	}
	run, err := buildRetireRun(viewer.NewSystemViewerContext(ctx), retireEnv{db: db, io: io, input: in, scope: scope})
	if err != nil {
		return err
	}
	receipt, err := run.run()
	if err != nil {
		return err
	}
	return writeMaintJSON(io.Out, receipt)
}

// readKeyRetire 读取并校验范围内的受控文件，不在错误中回显路径或正文。
func readKeyRetire(io maintIO) (keyRetireInput, maintKeyScope, error) {
	var in keyRetireInput
	if readMaintJSON(io.Env("PLAT_PER_RETIRE_FILE"), &in) != nil {
		return in, maintKeyScope{}, errMaintInput
	}
	scope, err := in.target()
	if err != nil {
		return in, maintKeyScope{}, errMaintInput
	}
	return in, scope, nil
}

// loadRetireRepo 只按当前企业装载密钥设施和正式装配的维护任务。
func loadRetireRepo(env retireEnv) (data.SecretRepo, error) {
	keys, err := loadMaintKeys(env.io.Env("PLAT_PER_KEYS_FILE"))
	if err != nil {
		return data.SecretRepo{}, errMaintGate
	}
	return maintSecretRepo(env.db, keys, env.scope.Edition.Tenant)
}

// buildRetireRun 完成身份和密钥设施核验后构造上下文，再核对退役状态和人员隔离。
func buildRetireRun(ctx context.Context, env retireEnv) (retireRun, error) {
	if env.db == nil {
		return retireRun{}, errMaintGate
	}
	actor, err := maintLoginScope(ctx, env.db, env.scope, env.io)
	if err != nil {
		return retireRun{}, errMaintAuth
	}
	repo, err := loadRetireRepo(env)
	if err != nil {
		return retireRun{}, errMaintGate
	}
	run := retireRun{ctx: ctx, repo: repo, scope: env.scope, backup: env.input.Backup, actor: actor, io: env.io, db: env.db.Client}
	return run.checked(ctx, env)
}

// checked 核对已退役状态和人员隔离：只读时回读已退役，显式执行才拒绝重复办理。
func (r retireRun) checked(ctx context.Context, env retireEnv) (retireRun, error) {
	done, err := maintRetired(ctx, r.db, r.scope.Edition.Tenant, maintKeyObject(r.scope.Edition))
	// 已退出版本带执行开关即拒绝，不能再次进入退役路径。
	if err != nil || done && maintExecute(env.io.Env) {
		return retireRun{}, errMaintGate
	}
	// 同一自然人不得既准备任务或重封又做退役核对。
	if err = checkRetireSeparation(ctx, r.db, r.scope.Edition, r.actor); err != nil {
		return retireRun{}, err
	}
	r.retired = done
	return r, nil
}

// checkRetireSeparation 任务发起人与重封准备人都必须和核对人属于不同自然人。
func checkRetireSeparation(ctx context.Context, db *ent.Client, e data.KeyEdition, actor maintActor) error {
	task, err := retireTask(ctx, db, e)
	if err != nil {
		return errMaintGate
	}
	// 任务发起人与当前核对人必须能还原成两个不同自然人。
	makerRoot, err := maintBindingRoot(ctx, db, e.Tenant, task.InitiatorBindingID)
	if err != nil {
		return errMaintGate
	}
	if makerRoot == actor.PersonRoot {
		return errMaintSamePerson
	}
	// 任务可换人登记，但已做过的重封准备人同样不得再核。
	check := maintPersonCheck{Scope: maintAuditScope{TenantID: e.Tenant, Action: "PER_RESEAL", ObjectKey: maintKeyObject(e)}, PersonRoot: actor.PersonRoot}
	prepared, err := maintPreparedBy(ctx, db, check)
	if err != nil {
		return errMaintGate
	}
	if prepared {
		return errMaintSamePerson
	}
	return nil
}

// retireTask 读取已登记退钥指令后立即回滚，只用于锁外读取核验。
func retireTask(ctx context.Context, db *ent.Client, e data.KeyEdition) (*ent.HcmExecution, error) {
	tx, err := db.Tx(ctx)
	if err != nil {
		return nil, errMaintGate
	}
	defer cleanup.Finish(tx.Rollback)
	job, err := data.RegisteredRetire(ctx, tx, e)
	if err != nil || job == nil {
		return nil, errMaintGate
	}
	return job, nil
}

// run 先盘点，显式开关后调用 Retire 的库存与备份双门槛。
func (r retireRun) run() (keyRetireReceipt, error) {
	pending, err := r.repo.PendingCounts(r.ctx, r.scope.Edition)
	if err != nil {
		return keyRetireReceipt{}, errMaintGate
	}
	// 只读盘点沿用已有退役状态，显式执行后由下面的退役结果置位。
	receipt := keyRetireReceipt{TenantID: r.scope.Edition.Tenant, Item: r.scope.Edition.Item,
		OldVersion: r.scope.Edition.Version, Pending: pending, Executed: maintExecute(r.io.Env), Retired: r.retired}
	if !receipt.Executed {
		return receipt, nil
	}
	// 既有 Retire 在独占锁内再次核库存、后继、排空和备份回调。
	if err = r.repo.Retire(r.ctx, r.scope.Edition.Item, r.scope.Edition.Version, r.reconcile); err != nil {
		return keyRetireReceipt{}, errMaintGate
	}
	if r.record() != nil {
		return keyRetireReceipt{}, errMaintGate
	}
	receipt.Retired = true
	return receipt, nil
}

// reconcile 校验独立备份确认与本次旧钥范围完全一致。
func (r retireRun) reconcile(_ context.Context, e data.KeyEdition) error {
	return r.backup.check(e)
}

// record 登记本次退役操作人和旧版范围，不写任何密钥材料。
func (r retireRun) record() error {
	ev := maintEvent{TenantID: r.scope.Edition.Tenant, BookID: r.actor.BookID, RequestKey: r.scope.Operator.RequestKey,
		Action: "PER_RETIRE", ObjectKey: maintKeyObject(r.scope.Edition), Outcome: "COMPLETED", Actor: r.actor,
		Details: maintEventDetails{BindingID: r.actor.BindingID, Item: r.scope.Edition.Item, Version: r.scope.Edition.Version,
			Evidence: r.backup.EvidenceRef}}
	return recordMaintEvent(r.ctx, r.db, ev)
}
