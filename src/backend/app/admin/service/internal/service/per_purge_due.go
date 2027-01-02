// 到期封闭、清除和混件接办由唯一服务的正式定时入口发起，逐企业复核后处理。
package service

import (
	"context"
	"errors"
	"fmt"
	"time"

	"entgo.io/ent/dialect/sql"

	"go-wind-admin/app/admin/service/internal/cleanup"
	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/data/ent"
	a "go-wind-admin/app/admin/service/internal/data/ent/hcmperarchivemap"
	u "go-wind-admin/app/admin/service/internal/data/ent/hcmperretention"
	s "go-wind-admin/app/admin/service/internal/data/ent/hcmpersecret"
	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/app/admin/service/internal/roles"
)

// purgeDuePage 单页领取的到期事项数，余下留给下一轮。
const purgeDuePage = 100

// purgeDuePages 单轮每阶段最多翻页数，避免一次触发占用整轮预算。
const purgeDuePages = 5

// DuePurgeDeps 是调度方注入的时点、库外副本和删除器；缺失时不得假报成功。
type DuePurgeDeps struct {
	Progress    *PurgeProgress                                                         // 由定时器跨轮保留，独立调用不截断扫描
	At          time.Time                                                              // 本轮判定时点
	Journal     data.PurgeJournal                                                      // 快照外连续事件副本
	Objects     PurgeStorage                                                           // 外置删除与查证器
	WithLock    func(context.Context, per.PurgeKey, func(context.Context) error) error // 与外置资料竞争写者共用同一会话互斥
	Now         func() time.Time                                                       // 记录清除时刻，隔离用例换成业务钟，生产不填
	dispatchNow func() time.Time                                                       // 隔离用例模拟等待授权过期，生产在锁内取系统时间
}

// RunDuePurges 定时入口：先重试已封闭待清除，再按锁内重算封闭到期用途，最后接办混件。
// 只扫描已登记密钥的企业；未登记密钥时不构造依赖，也不动任何资料。
func RunDuePurges(ctx context.Context, db *ent.Client, keys *data.PersonnelKeys, at time.Time) (int, error) {
	return RunDuePurgesWith(ctx, db, keys, DuePurgeDeps{At: at})
}

// RunDuePurgesWith 允许受控部署注入库外副本和删除器；未注入时按待处理停止。
func RunDuePurgesWith(ctx context.Context, db *ent.Client, keys *data.PersonnelKeys, deps DuePurgeDeps) (int, error) {
	if db == nil || keys == nil || deps.At.IsZero() {
		return 0, roles.ErrInvalid
	}
	done, failure := 0, error(nil)
	phases := deps.Progress.phases(keys.Tenants())
	for i, phase := range phases {
		if ctx.Err() != nil {
			return done, errors.Join(failure, ctx.Err())
		}
		// 每个阶段都有独立预算起点，耗完整轮后下次先做下一队列。
		in := tenantPurge{db: db, keys: keys, tenant: phase.tenant, at: deps.At, deps: deps}
		count, err := runTenantPurge(ctx, in, phase.stage)
		done += count
		if err != nil && failure == nil {
			failure = fmt.Errorf("企业 %d: %w", phase.tenant, err)
		}
		deps.Progress.resume(phases[(i+1)%len(phases)])
	}
	return done, failure
}

// tenantPurge 一个企业的本轮输入，避免调度参数逐层扩张。
type tenantPurge struct {
	db     *ent.Client         // 隔离企业库
	keys   *data.PersonnelKeys // 企业密钥目录
	tenant int64               // 当前企业
	at     time.Time           // 本轮时点
	deps   DuePurgeDeps        // 库外副本、删除器与部门资格
}

// runTenantPurge 各阶段独立装配同一企业的受控依赖。
func runTenantPurge(ctx context.Context, in tenantPurge, stage string) (int, error) {
	repo := data.PurgeAssemblyWithOptions(data.PurgeAssemblyOptions{DB: in.db, Keys: in.keys, Tenant: in.tenant,
		At: in.at, Now: in.deps.Now, Journal: in.deps.Journal, AllowObjects: in.deps.Objects != nil && in.deps.WithLock != nil})
	if repo.Store.Keys == nil {
		return 0, nil
	}
	// 计期共用一轮时点，接办权限另在派单时重取。
	repo.WithLock = in.deps.WithLock
	task := purgeDue{repo: repo, at: in.at, progress: in.deps.Progress}
	task.svc = PurgeService{Store: repo, Objects: in.deps.Objects, WithLock: repo.WithLock}
	if repo.WithLock == nil {
		task.svc.WithLock = directLock
	}
	task.mixed = data.MixedJob{Repo: repo}.At(in.deps.dispatchNow)
	return task.runPhase(ctx, purgePhase{in.tenant, stage})
}

// runPhase 只在本阶段使用已核准的企业密钥和锁。
func (p purgeDue) runPhase(ctx context.Context, phase purgePhase) (int, error) {
	switch phase.stage {
	case "retry":
		return p.retry(ctx, phase.tenant)
	case "open":
		return p.open(ctx, phase.tenant)
	case "closed":
		return p.closed(ctx, phase.tenant)
	}
	return 0, roles.ErrInvalid
}

// directLock 库内密文只依赖行锁和版本条件，本装配没有外置对象需要会话级互斥。
func directLock(ctx context.Context, _ per.PurgeKey, run func(context.Context) error) error {
	return run(ctx)
}

// purgeDue 单企业的一轮处理，业务时点只由调度方给出。
type purgeDue struct {
	progress *PurgeProgress // 逐企业、逐阶段的内存进度
	repo     data.PurgeRepo // 已核企业、密钥和用途期限
	svc      PurgeService   // 复用同一清除编排
	mixed    data.MixedJob  // 同日只接办一次并逐日提醒
	at       time.Time      // 本轮判定时点
}

// retry 已封闭但结果未完成的件逐份重试，已清除或未知结果的件由仓储自行核对。
func (p purgeDue) retry(ctx context.Context, tenant int64) (int, error) {
	done, failure := 0, error(nil)
	cursor := p.progress.cursor(tenant, "retry")
	after := cursor.after
	for page := 0; cursor.allowed(page); page++ {
		// 已封闭或删除中件按行号续页；旧系统迁出件和零代件不进入定时任务。
		rows, err := p.retryRows(ctx, tenant, after)
		if err != nil {
			return done, err
		}
		// 每页逐件执行并对账，下一页沿用原始行号游标。
		count, first := p.retryPage(ctx, tenant, rows)
		done, failure = done+count, errors.Join(failure, first)
		// 超时保留最后尝试位置，完整处理尾页才回绕。
		if cursor.finished(ctx, len(rows)) {
			return done, errors.Join(failure, ctx.Err())
		}
		after = rows[len(rows)-1].ID
	}
	return done, failure
}

// retryRows 取本页待重试对象，旧迁出件和零代件在查询条件中已排除。
func (p purgeDue) retryRows(ctx context.Context, tenant, after int64) ([]*ent.HcmPerSecret, error) {
	return p.repo.Store.DB.HcmPerSecret.Query().Where(s.TenantID(tenant), s.EraseStateIn("SEALED", "DELETING"),
		s.EraseEpochGT(0), s.IDGT(after), excludeLegacy(s.FieldID)).Order(ent.Asc(s.FieldID)).
		Select(s.FieldID, s.FieldUID, s.FieldItem, s.FieldEraseEpoch, s.FieldEraseState, s.FieldObjectKey).Limit(purgeDuePage).All(ctx)
}

// excludeLegacy 分页前按企业和资料号排除旧迁出件，MIXED 指向的是独立副本。
func excludeLegacy(field string) func(*sql.Selector) {
	return func(q *sql.Selector) {
		m := sql.Table(a.Table)
		legacy := sql.Select(m.C(a.FieldID)).From(m).Where(sql.And(
			sql.ColumnsEQ(m.C(a.FieldTenantID), q.C(s.FieldTenantID)),
			sql.ColumnsEQ(m.C(a.FieldSecretID), q.C(field)),
			sql.In(m.C(a.FieldObjectKind), "FILE", "ARTIFACT")))
		q.Where(sql.NotExists(legacy))
	}
}

// retryPage 每份已封闭件单独执行；删除中无删除器时明确报警，不静默跳过。
func (p purgeDue) retryPage(ctx context.Context, tenant int64, rows []*ent.HcmPerSecret) (int, error) {
	done, failure := 0, error(nil)
	cursor := p.progress.cursor(tenant, "retry")
	for _, row := range rows {
		if ctx.Err() != nil {
			break
		}
		count, err := p.retryOne(ctx, tenant, row)
		cursor.save(row.ID)
		done += count
		if err != nil && failure == nil {
			failure = fmt.Errorf("重试清除 %d: %w", row.ID, err)
		}
	}
	return done, failure
}

// retryOne 外置件没有对象锁或删除器时保留定位并告警。
func (p purgeDue) retryOne(ctx context.Context, tenant int64, row *ent.HcmPerSecret) (int, error) {
	if (row.EraseState == "DELETING" || row.ObjectKey != nil) && (p.svc.Objects == nil || p.repo.WithLock == nil) {
		return 0, ErrPurgeStorage
	}
	key := per.PurgeKey{Tenant: tenant, ID: row.ID, UID: row.UID, Item: row.Item, Epoch: row.EraseEpoch}
	return p.svc.count(ctx, key)
}

// open 到期清单只作粗筛，封读和清除代次均由仓储在锁内按现行事实重算。
func (p purgeDue) open(ctx context.Context, tenant int64) (int, error) {
	done, failure := 0, error(nil)
	cursor := p.progress.cursor(tenant, "open")
	after := cursor.after
	seen := map[int64]bool{}
	for page := 0; cursor.allowed(page); page++ {
		// 开放用途只作候选清单，真正封闭前仍在锁内重算。
		rows, err := p.repo.Store.DB.HcmPerRetention.Query().Where(u.TenantID(tenant), u.State("OPEN"), u.IDGT(after), excludeLegacy(u.FieldSecretID)).
			Order(ent.Asc(u.FieldID)).Limit(purgeDuePage).All(ctx)
		if err != nil {
			return done, err
		}
		count, first := p.openPage(ctx, tenant, rows, seen)
		done, failure = done+count, errors.Join(failure, first)
		// 超时保留最后尝试位置，完整处理尾页才回绕。
		if cursor.finished(ctx, len(rows)) {
			return done, errors.Join(failure, ctx.Err())
		}
		after = rows[len(rows)-1].ID
	}
	return done, failure
}

// openPage 只处理明确到期且本轮尚未封闭的资料，封底后立即交给清除编排。
func (p purgeDue) openPage(ctx context.Context, tenant int64, rows []*ent.HcmPerRetention, seen map[int64]bool) (int, error) {
	expired, err := p.expired(ctx, rows)
	if err != nil {
		return 0, err
	}
	cursor := p.progress.cursor(tenant, "open")
	return cursor.visit(ctx, rows, seen, func(id int64) (int, error) {
		if !expired[id] {
			return 0, nil
		}
		seen[id] = true
		return p.sealOne(ctx, tenant, id)
	})
}

// visit 按用途扫描行而非原件编号续扫，处理完或尝试过才保存位置。
func (c purgeCursor) visit(ctx context.Context, rows []*ent.HcmPerRetention, seen map[int64]bool, run func(int64) (int, error)) (int, error) {
	done, failure := 0, error(nil)
	for _, row := range rows {
		if ctx.Err() != nil {
			break
		}
		// 多份用途只需办理一次，但必须逐行推进游标。
		if !seen[row.SecretID] {
			count, err := run(row.SecretID)
			done += count
			if err != nil && failure == nil {
				failure = fmt.Errorf("资料办理 %d: %w", row.SecretID, err)
			}
		}
		c.save(row.ID)
	}
	return done, failure
}

// sealOne 先封闭再清除，任何一步失败都保持已封闭状态供下一轮重试。
func (p purgeDue) sealOne(ctx context.Context, tenant, id int64) (int, error) {
	key, err := p.seal(ctx, tenant, id)
	if err != nil {
		if p.sealedByOther(ctx, tenant, id) {
			return 0, nil
		}
		return 0, err
	}
	if key.Epoch == 0 {
		return 0, nil
	}
	// 删除不在请求路径上等待，同一轮由正式清除编排异步完成。
	return p.svc.count(ctx, key)
}

// sealedByOther 并发调度已封闭或清除且无开放用途时按原回执回读，不重复告警。
func (p purgeDue) sealedByOther(ctx context.Context, tenant, id int64) bool {
	open, err := p.repo.Store.DB.HcmPerRetention.Query().Where(u.TenantID(tenant), u.SecretID(id), u.State("OPEN")).Exist(ctx)
	if err != nil || open {
		return false
	}
	ok, err := p.repo.Store.DB.HcmPerSecret.Query().Where(s.TenantID(tenant), s.ID(id),
		s.Or(s.EraseState("SEALED"), s.EraseState("DELETING"), s.EraseState("PURGED"))).Exist(ctx)
	return err == nil && ok
}

// expired 事务内按现有计期实现取结论，只把明确到期的资料交给封闭，暂缓与未决不代签。
func (p purgeDue) expired(ctx context.Context, rows []*ent.HcmPerRetention) (map[int64]bool, error) {
	out := map[int64]bool{}
	if len(rows) == 0 {
		return out, nil
	}
	tx, err := p.repo.Store.DB.Tx(ctx)
	if err != nil {
		return out, errors.New("到期清单读取失败")
	}
	defer cleanup.Finish(tx.Rollback)
	uses := retentionUses(rows)
	// 事务内批量重算，不能把候选行的静态日期当作结论。
	decisions, err := p.repo.Clock.Classify(ctx, tx, uses)
	if err != nil || len(decisions) != len(uses) {
		return out, errors.New("到期结论不可用")
	}
	return expiredSecrets(rows, decisions), nil
}

// retentionUses 将候选行的当前版本一次性交给既有计期实现。
func retentionUses(rows []*ent.HcmPerRetention) []data.PurgeUse {
	uses := make([]data.PurgeUse, len(rows))
	for i, row := range rows {
		uses[i] = data.PurgeUse{Tenant: row.TenantID, ID: row.ID, Version: row.Version}
	}
	return uses
}

// expiredSecrets 只保留明确到期的原件，未决和暂缓不进入封闭队列。
func expiredSecrets(rows []*ent.HcmPerRetention, decisions map[data.PurgeUse]data.PurgeDecision) map[int64]bool {
	out := map[int64]bool{}
	for _, row := range rows {
		if decisions[data.PurgeUse{Tenant: row.TenantID, ID: row.ID, Version: row.Version}] == data.PurgeExpired {
			out[row.SecretID] = true
		}
	}
	return out
}

// seal 按资料当前版本先封闭，回读行版仅用于本轮定位，不作为下次依据。
func (p purgeDue) seal(ctx context.Context, tenant, id int64) (per.PurgeKey, error) {
	row, err := p.repo.Store.DB.HcmPerSecret.Query().Where(s.TenantID(tenant), s.ID(id), s.EraseState("OPEN"), s.EraseEpoch(0)).
		Select(s.FieldID, s.FieldUID, s.FieldItem, s.FieldVersion).Only(ctx)
	if err != nil {
		return per.PurgeKey{}, errors.New("待封闭资料不可用")
	}
	ref := data.SecretRef{Tenant: tenant, ID: row.ID, UID: row.UID, Item: row.Item, Version: row.Version}
	return p.repo.Seal(ctx, ref)
}

// closed 已关闭用途且原件仍开放的整件就是待拆混件，接办与提醒同一天只登记一次。
func (p purgeDue) closed(ctx context.Context, tenant int64) (int, error) {
	done, failure := 0, error(nil)
	cursor := p.progress.cursor(tenant, "closed")
	after := cursor.after
	seen := map[int64]bool{}
	for page := 0; cursor.allowed(page); page++ {
		// 逐页回查封闭份额，仍开放的整件才需要混件接办。
		rows, err := p.repo.Store.DB.HcmPerRetention.Query().Where(u.TenantID(tenant), u.State("CLOSED"), u.IDGT(after), stillOpen, excludeLegacy(u.FieldSecretID)).
			Order(ent.Asc(u.FieldID)).Select(u.FieldID, u.FieldSecretID).Limit(purgeDuePage).All(ctx)
		if err != nil {
			return done, err
		}
		count, first := p.closedPage(ctx, tenant, rows, seen)
		done, failure = done+count, errors.Join(failure, first)
		// 超时保留最后尝试位置，完整处理尾页才回绕。
		if cursor.finished(ctx, len(rows)) {
			return done, errors.Join(failure, ctx.Err())
		}
		after = rows[len(rows)-1].ID
	}
	return done, failure
}

// closedPage 复核是否仍有未拆清的整件，只有仍需接办时登记当日投递。
func (p purgeDue) closedPage(ctx context.Context, tenant int64, rows []*ent.HcmPerRetention, seen map[int64]bool) (int, error) {
	refs, err := p.openRefs(ctx, tenant, rows)
	if err != nil {
		return 0, err
	}
	cursor := p.progress.cursor(tenant, "closed")
	// 批量重查的原件顺序不影响逐用途进度。
	return cursor.visit(ctx, rows, seen, func(id int64) (int, error) {
		ref, ok := refs[id]
		if !ok {
			return 0, nil
		}
		seen[id] = true
		return p.dispatch(ctx, ref)
	})
}

// dispatch 整件撤用后仍须重核保全进度，无需接办时尝试封底，不能把空操作计作成功。
func (p purgeDue) dispatch(ctx context.Context, ref data.SecretRef) (int, error) {
	due, err := p.repo.MixedDue(ctx, ref)
	if err != nil {
		return 0, err
	}
	if !due {
		// 既有用途均已关闭，独立副本到齐后由 Seal 在锁内再次核对。
		return p.sealOne(ctx, ref.Tenant, ref.ID)
	}
	return p.mixed.Enqueue(ctx, ref)
}

// openRefs 一次重查本页原件，数据库故障必须上报。
func (p purgeDue) openRefs(ctx context.Context, tenant int64, rows []*ent.HcmPerRetention) (map[int64]data.SecretRef, error) {
	ids := make([]int64, 0, len(rows))
	for _, row := range rows {
		ids = append(ids, row.SecretID)
	}
	if len(ids) == 0 {
		return nil, nil
	}
	live, err := p.repo.Store.DB.HcmPerSecret.Query().Where(s.TenantID(tenant), s.IDIn(ids...), s.EraseState("OPEN"), s.EraseEpoch(0)).
		Select(s.FieldID, s.FieldUID, s.FieldItem, s.FieldVersion).Order(ent.Asc(s.FieldID)).All(ctx)
	if err != nil {
		return nil, errors.New("混件原件读取失败")
	}
	// 只返回定位字段，不读取原文。
	out := make(map[int64]data.SecretRef, len(live))
	for _, v := range live {
		out[v.ID] = data.SecretRef{Tenant: tenant, ID: v.ID, UID: v.UID, Item: v.Item, Version: v.Version}
	}
	return out, nil
}

// stillOpen 在分页前剔除已封底或清除的原件，不让历史用途挤占接办名额。
func stillOpen(q *sql.Selector) {
	carrier := sql.Table(s.Table)
	live := sql.Select(carrier.C(s.FieldID)).From(carrier).Where(sql.And(
		sql.ColumnsEQ(carrier.C(s.FieldTenantID), q.C(u.FieldTenantID)), sql.ColumnsEQ(carrier.C(s.FieldID), q.C(u.FieldSecretID)),
		sql.EQ(carrier.C(s.FieldEraseState), "OPEN"), sql.EQ(carrier.C(s.FieldEraseEpoch), 0)))
	q.Where(sql.Exists(live))
}
