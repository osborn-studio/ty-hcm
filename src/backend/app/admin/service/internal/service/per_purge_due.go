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

// DuePurgeDeps 是调度方注入的时点、库外副本、删除器和混件部门来源；缺失时不得假报成功。
type DuePurgeDeps struct {
	Progress   *PurgeProgress                                                         // 由定时器跨轮保留，独立调用不截断扫描
	At         time.Time                                                              // 本轮判定时点
	Journal    data.PurgeJournal                                                      // 快照外连续事件副本
	Objects    PurgeStorage                                                           // 外置删除与查证器
	WithLock   func(context.Context, per.PurgeKey, func(context.Context) error) error // 与外置资料竞争写者共用同一会话互斥
	Department func(context.Context, *ent.Tx, data.MixedSource) (uint32, error)       // 混件接办部门资格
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
	for _, tenant := range keys.Tenants() {
		// 每个企业独立构造本轮依赖，不共享半成品状态。
		count, err := runTenantPurge(ctx, tenantPurge{db: db, keys: keys, tenant: tenant, at: deps.At, deps: deps})
		done += count
		// 单企业失败不影响其余企业，首个失败由调用方记录后留待下一轮。
		if err != nil && failure == nil {
			failure = fmt.Errorf("企业 %d: %w", tenant, err)
		}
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

// runTenantPurge 一个企业复用同一集合的清除依赖和混件接办器。
func runTenantPurge(ctx context.Context, in tenantPurge) (int, error) {
	repo := data.PurgeAssemblyWithOptions(data.PurgeAssemblyOptions{DB: in.db, Keys: in.keys, Tenant: in.tenant,
		At: in.at, Journal: in.deps.Journal, AllowObjects: in.deps.Objects != nil && in.deps.WithLock != nil})
	if repo.Store.Keys == nil {
		return 0, nil
	}
	// 同一轮清除、混件共用一份已核依赖和时点。
	repo.WithLock = in.deps.WithLock
	task := purgeDue{repo: repo, at: in.at, progress: in.deps.Progress}
	task.svc = PurgeService{Store: repo, Objects: in.deps.Objects, WithLock: repo.WithLock}
	if repo.WithLock == nil {
		task.svc.WithLock = directLock
	}
	department := in.deps.Department
	if department == nil {
		department = data.MixedDepartment
	}
	task.mixed = data.MixedJob{Repo: repo, Department: department}.At(func() time.Time { return in.at })
	sealed, first := task.retry(ctx, in.tenant)
	opens, second := task.open(ctx, in.tenant)
	mixed, third := task.closed(ctx, in.tenant)
	// 各阶段独立汇总，任一失败仍返回已处理数量。
	return sealed + opens + mixed, errors.Join(first, second, third)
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
		if len(rows) < purgeDuePage {
			cursor.save(0)
			break
		}
		after = rows[len(rows)-1].ID
		cursor.save(after)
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
	for _, row := range rows {
		// 删除中且未配置删除器时必须明确报警，不能静默跳过。
		if (row.EraseState == "DELETING" || row.ObjectKey != nil) && (p.svc.Objects == nil || p.repo.WithLock == nil) {
			if failure == nil {
				failure = fmt.Errorf("重试清除 %d: %w", row.ID, ErrPurgeStorage)
			}
			continue
		}
		// 每份按原对象版本单独执行，失败只记首个错误。
		key := per.PurgeKey{Tenant: tenant, ID: row.ID, UID: row.UID, Item: row.Item, Epoch: row.EraseEpoch}
		if err := p.svc.Run(ctx, key); err != nil {
			if failure == nil {
				failure = fmt.Errorf("重试清除 %d: %w", row.ID, err)
			}
			continue
		}
		done++
	}
	return done, failure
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
		if len(rows) < purgeDuePage {
			cursor.save(0)
			break
		}
		after = rows[len(rows)-1].ID
		cursor.save(after)
	}
	return done, failure
}

// openPage 只处理明确到期且本轮尚未封闭的资料，封底后立即交给清除编排。
func (p purgeDue) openPage(ctx context.Context, tenant int64, rows []*ent.HcmPerRetention, seen map[int64]bool) (int, error) {
	expired, err := p.expired(ctx, rows)
	if err != nil {
		return 0, err
	}
	done, failure := 0, error(nil)
	// 同一原件有多份用途时，本轮只封闭和清除一次。
	for _, row := range rows {
		if !expired[row.SecretID] || seen[row.SecretID] {
			continue
		}
		seen[row.SecretID] = true
		count, err := p.sealOne(ctx, tenant, row.SecretID)
		done += count
		if err != nil && failure == nil {
			failure = fmt.Errorf("封闭 %d: %w", row.SecretID, err)
		}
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
	if err = p.svc.Run(ctx, key); err != nil {
		return 0, err
	}
	return 1, nil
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
		if len(rows) < purgeDuePage {
			cursor.save(0)
			break
		}
		after = rows[len(rows)-1].ID
		cursor.save(after)
	}
	return done, failure
}

// closedPage 复核是否仍有未拆清的整件，只有仍需接办时登记当日投递。
func (p purgeDue) closedPage(ctx context.Context, tenant int64, rows []*ent.HcmPerRetention, seen map[int64]bool) (int, error) {
	done, failure := 0, error(nil)
	refs, err := p.openRefs(ctx, tenant, rows)
	if err != nil {
		return 0, err
	}
	// 复查前已经完成的原件自然退出，其余每件只派一次。
	for _, ref := range refs {
		if seen[ref.ID] {
			continue
		}
		seen[ref.ID] = true
		count, err := p.dispatch(ctx, ref)
		done += count
		if err != nil && failure == nil {
			failure = fmt.Errorf("混件接办 %d: %w", ref.ID, err)
		}
	}
	return done, failure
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
	if err = p.mixed.Run(ctx, ref); err != nil {
		return 0, err
	}
	return 1, nil
}

// openRefs 一次重查本页原件，数据库故障必须上报。
func (p purgeDue) openRefs(ctx context.Context, tenant int64, rows []*ent.HcmPerRetention) ([]data.SecretRef, error) {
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
	out := make([]data.SecretRef, 0, len(live))
	for _, v := range live {
		out = append(out, data.SecretRef{Tenant: tenant, ID: v.ID, UID: v.UID, Item: v.Item, Version: v.Version})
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
