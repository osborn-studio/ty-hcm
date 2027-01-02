// 清除与撤用复用资料库和调用方的业务锁。全部依赖必须由受控任务提供。
package data

import (
	"context"
	"errors"
	"time"

	"go-wind-admin/app/admin/service/internal/cleanup"
	"go-wind-admin/app/admin/service/internal/data/ent"
	s "go-wind-admin/app/admin/service/internal/data/ent/hcmpersecret"
	"go-wind-admin/app/admin/service/internal/data/ent/predicate"
	"go-wind-admin/app/admin/service/internal/per"
)

// PurgeRepo Guard 必须先核同会话对象锁，再按统一序取业务锁，核归属、混件、副本及事件水位。
type PurgeRepo struct {
	replay      bool                                                                   // 隔离复清时，库外已有最终清除回执
	Inventory   PurgeInventory                                                         // 可独立注入逐件去向核验，缺失时须由库外副本提供
	verifySplit func(context.Context, *ent.Tx, splitClaim) bool                        // 受控核准与正式引用证明，现有表不足以装配
	WithLock    func(context.Context, per.PurgeKey, func(context.Context) error) error // 封闭外置件前持有，与投递方共用。
	Store       SecretRepo                                                             // 复用 0019 正式资料与 0020 归单副本
	Clock       PurgeClock                                                             // 0055 逐用途结论
	Guard       func(context.Context, *ent.Tx, per.PurgeKey) (per.PurgeScope, error)   // 缺席拒办
	Record      func(context.Context, *ent.Tx, PurgeEvent) error                       // 同事务记撤权、意图和回执并交连续事件复制
	Journal     PurgeJournal                                                           // 快照外连续事件副本，缺失时不清除
	Now         func() time.Time                                                       // 记录撤权和清除的时刻，不填用系统时间
}

// moment 清除时刻按实际发生记录，不能用本轮开始时的判定时点代替。
func (r PurgeRepo) moment() time.Time {
	if r.Now != nil {
		return r.Now().UTC()
	}
	return time.Now().UTC()
}

// PurgeEvent 不含原文、文件路径、摘要或标记。撤用按每份用途和原版防重。
// 删除意图按对象和代次唯一，封止后重判的尝试另按行版区分。
type PurgeEvent struct {
	Part    int          // 批序，从一开始
	Total   int          // 本事件批数
	Through int64        // 该批对应的库外连续序号
	Key     per.PurgeKey // 资料及代次
	Version int64        // 转换后的行版
	Stage   string       // 关闭用途、混件告警、封闭、投递、回封或清除
	Revoked []PurgeUse   // 本次新关闭的用途原版本
}

// purgeTxn 单次复核只能在当前事务有效，不跨提交复用。
type purgeTxn struct {
	*ent.Tx                             // 持有原行锁
	repo          PurgeRepo             // 清除依赖
	key           per.PurgeKey          // 本次核对目标
	scope         per.PurgeScope        // 最新范围
	archive       *ent.HcmPerArchiveMap // 仅受控迁出的原件有此凭据
	row           *ent.HcmPerSecret     // 当前状态和定位
	objectCleared bool                  // 外置在途盘点已清时仅可按原定位查证
	held          bool                  // 事务是否已交给调用方
	now           time.Time             // 记账时刻，不用于计算期限
}

// locked 先复核业务依据，再核本企业不可变资料身份和代次。
func (r PurgeRepo) locked(ctx context.Context, key per.PurgeKey) (*purgeTxn, error) {
	if !r.available(key) {
		return nil, errSecret
	}
	tx, err := r.Store.DB.Tx(ctx)
	if err != nil {
		return nil, errSecretFault
	}
	p := &purgeTxn{Tx: tx, repo: r, key: key}
	// 异常退出同样不得遗留开放事务。
	defer p.releaseUnlessHeld()
	if err = lockUseJob(ctx, tx, key.Tenant, key.ID); err != nil {
		return nil, errSecret
	}
	if err = p.load(ctx); err != nil {
		return nil, err
	}
	p.held = true
	return p, nil
}

// available 缺少锁、时钟、回执或企业归属时不进入清除事务。
func (r PurgeRepo) available(k per.PurgeKey) bool {
	return r.Store.DB != nil && r.Store.Keys != nil && k.Tenant == r.Store.Keys.tenant && k.ID > 0 && k.UID != "" &&
		k.Epoch >= 0 && r.Clock != nil && r.Guard != nil && r.Record != nil
}

// releaseUnlessHeld 异常退出时关闭未移交的事务。
func (p *purgeTxn) releaseUnlessHeld() {
	if !p.held {
		cleanup.Finish(p.Rollback)
	}
}

// load 行号、企业、用途、不可变编号和代次必须同时一致。
func (p *purgeTxn) load(ctx context.Context) error {
	if err := p.loadScope(ctx); err != nil {
		return err
	}
	if err := p.loadRow(ctx); err != nil {
		return err
	}
	// 迁出映射和库外回执都通过后才允许继续。
	if err := p.bindArchive(ctx); err != nil {
		return err
	}
	if err := p.verifyJournal(ctx); err != nil {
		return err
	}
	return p.inventory(ctx)
}

// loadScope 只读取守卫核定范围，待处理错误保持原语义。
func (p *purgeTxn) loadScope(ctx context.Context) error {
	scope, err := p.repo.Guard(ctx, p.Tx, p.key)
	if err != nil {
		if errors.Is(err, ErrPurgePending) {
			return err
		}
		return errSecret
	}
	if !scope.Covers(p.key.Item) {
		return errSecret
	}
	p.scope = scope
	return nil
}

// loadRow 锁住原行并加载版本、摘要和定位，不加载密文、标记或人员资料。
func (p *purgeTxn) loadRow(ctx context.Context) error {
	k := p.key
	row, err := p.HcmPerSecret.Query().Where(s.ID(k.ID), s.TenantID(k.Tenant), s.UID(k.UID), s.Item(k.Item),
		s.EraseEpoch(k.Epoch), purgeCarrier()).Select(s.FieldID, s.FieldPersonID, s.FieldCaseID, s.FieldBatchID, s.FieldCommandID, s.FieldTenantID, s.FieldUID,
		s.FieldItem, s.FieldVersion, s.FieldDigest, s.FieldObjectKey, s.FieldEraseEpoch, s.FieldEraseState).ForUpdate().Only(ctx)
	if err != nil || row.Version <= 0 {
		return errSecret
	}
	p.row = row
	p.now = p.repo.moment()
	return nil
}

// verifyJournal 已封闭或已清除版本必须有库外连续副本回执，否则保持待处理。
func (p *purgeTxn) verifyJournal(ctx context.Context) error {
	if p.repo.Journal == nil {
		return ErrPurgePending
	}
	if p.key.Epoch == 0 {
		return nil
	}
	return p.confirmState(ctx)
}

// purgeCarrier 已清除行不能残存任何载体，其他行必须恰有一种载体。
func purgeCarrier() predicate.HcmPerSecret {
	return s.Or(
		s.And(s.EraseState("PURGED"), s.PurgedAtNotNil(), s.CipherIsNil(), s.ObjectKeyIsNil()),
		s.And(s.EraseStateNEQ("PURGED"), s.PurgedAtIsNil(), s.Or(s.And(s.CipherNotNil(), s.ObjectKeyIsNil()), s.And(s.CipherIsNil(), s.ObjectKeyNotNil()))),
	)
}

// uniqueObject 只认本企业独占的原版本键，遇到重复绑定交由盘点方处理。
func (p *purgeTxn) uniqueObject(ctx context.Context) bool {
	if p.row.ObjectKey == nil {
		return true
	}
	other, err := p.HcmPerSecret.Query().Where(s.TenantID(p.key.Tenant), s.ObjectKey(*p.row.ObjectKey), s.IDNEQ(p.key.ID)).Exist(ctx)
	return err == nil && !other
}

// change 所有物理状态转换均按原版和代次做条件更新。
func (p *purgeTxn) change() *ent.HcmPerSecretUpdate {
	row := p.row
	return p.HcmPerSecret.Update().Where(s.ID(row.ID), s.TenantID(row.TenantID), s.UID(row.UID), s.Item(row.Item),
		s.Version(row.Version), s.EraseState(row.EraseState), s.EraseEpoch(row.EraseEpoch), s.PurgedAtIsNil()).AddVersion(1)
}

// save 只有原行和受控事件同时成功才允许提交。
func (p *purgeTxn) save(ctx context.Context, b *ent.HcmPerSecretUpdate, event PurgeEvent) error {
	event.Key = p.key
	event.Version = p.row.Version
	if b != nil {
		n, err := b.Save(ctx)
		if err != nil || n != 1 {
			return errSecretFault
		}
		event.Version++
	}
	// 在提交本地行版前核实库外凭据，避免载体与回执分离。
	if err := p.recordVerified(ctx, event); err != nil {
		return err
	}
	if p.Commit() != nil {
		return errSecretFault
	}
	return nil
}

// recordVerified 失败时由调用者回滚，副本或回执未接收时保持待处理。
func (p *purgeTxn) recordVerified(ctx context.Context, event PurgeEvent) error {
	if err := p.repo.Record(ctx, p.Tx, event); err != nil {
		if errors.Is(err, ErrPurgePending) {
			return err
		}
		return errSecretFault
	}
	// 自定义记录器也必须能从独立副本读回本版内容。
	if event.Key.Epoch > 0 && !p.repo.replay {
		return p.confirmWritten(ctx, event)
	}
	return nil
}
