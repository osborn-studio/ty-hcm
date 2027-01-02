// 清除事件写入库外记录文件。事件先落盘再提交数据库，提交与否在事务结束时补记。
package data

import (
	"context"
	"errors"
	"log"
	"slices"
	"sync"

	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/app/admin/service/internal/purgelog"
)

// 固定错误只说明类别，不带人员和路径。
var (
	errLedgerUnregistered = errors.New("清除记录没有在库内登记，须先执行首次启用或恢复")
	errLedgerOther        = errors.New("清除记录不属于本数据库")
	errLedgerMissing      = errors.New("库内有清除痕迹，清除记录里却没有")
	errLedgerStale        = errors.New("数据库比清除记录旧，须先做恢复后的再次清除")
	errLedgerPending      = errors.New("上次中断的清除无法判定，须人工核对")
	errLedgerRepeated     = errors.New("清除事件重复")
)

// PurgeLedger 正式的清除记录和逐处核对。一个实例供一个进程使用，进程之间由文件锁互斥。
type PurgeLedger struct {
	store    *purgelog.Store // 记录目录
	keys     *PersonnelKeys  // 逐处核对时验读本件号码
	restored bool            // 恢复旧库后只核对，不追加事件

	mu     sync.Mutex              // 保护下列内存状态
	turns  map[*ent.Tx]*ledgerTurn // 正在使用记录的事务
	known  map[int64]string        // 本进程已核对一致的记录编号
	warned map[int64]string        // 上次报过的原因，相同原因不重复写日志
}

// ledgerTurn 一个事务独占一家企业记录的期间。
type ledgerTurn struct {
	*purgelog.Log       // 已核对的记录
	tenant        int64 // 企业
}

// NewPurgeLedger 供日常清除使用。没有记录目录时返回空，调用方保持待处理。
func NewPurgeLedger(store *purgelog.Store, keys *PersonnelKeys) *PurgeLedger {
	return &PurgeLedger{store: store, keys: keys, turns: map[*ent.Tx]*ledgerTurn{}, known: map[int64]string{}, warned: map[int64]string{}}
}

// NewRestoredLedger 供恢复旧库后再次清除使用。允许库比记录旧，不允许追加新事件。
func NewRestoredLedger(store *purgelog.Store, keys *PersonnelKeys) *PurgeLedger {
	g := NewPurgeLedger(store, keys)
	g.restored = true
	return g
}

// Current 返回企业当前水位，含本事务刚写入的事件。
func (g *PurgeLedger) Current(ctx context.Context, tx *ent.Tx, tenant int64) (int64, error) {
	l, err := g.turn(ctx, tx, tenant)
	if err != nil {
		return 0, err
	}
	return l.Water(), nil
}

// Append 落盘成功才返回水位。重复事件在写入前拒绝。
func (g *PurgeLedger) Append(ctx context.Context, tx *ent.Tx, e PurgeEvent) (int64, error) {
	l, err := g.turn(ctx, tx, e.Key.Tenant)
	if err != nil {
		return 0, err
	}
	if g.restored || ledgerRepeated(l.Active(), e) {
		return 0, g.blocked(e.Key.Tenant, errLedgerRepeated)
	}
	if err = l.Append(ledgerEvent(e)); err != nil {
		return 0, g.blocked(e.Key.Tenant, err)
	}
	return e.Through, nil
}

// Confirm 按水位次序回读本件本代的有效事件，退回和作废的不在内。
func (g *PurgeLedger) Confirm(ctx context.Context, tx *ent.Tx, q PurgeReceipt) ([]PurgeEvent, error) {
	l, err := g.turn(ctx, tx, q.Key.Tenant)
	if err != nil {
		return nil, err
	}
	// 条件为零值时不限制该项。
	var out []PurgeEvent
	for _, e := range l.Active() {
		v := purgeEventOf(q.Key.Tenant, e)
		if v.Key == q.Key && (q.Version == 0 || v.Version == q.Version) && (q.Stage == "" || v.Stage == q.Stage) &&
			(q.Through == 0 || v.Through == q.Through) {
			out = append(out, v)
		}
	}
	return out, nil
}

// turn 同一事务只取一次锁。首次使用时先判定遗留事件，再核对库与记录是否一致。
func (g *PurgeLedger) turn(ctx context.Context, tx *ent.Tx, tenant int64) (*ledgerTurn, error) {
	if g == nil || g.store == nil || tx == nil || tenant <= 0 {
		return nil, ErrPurgePending
	}
	g.mu.Lock()
	held := g.turns[tx]
	g.mu.Unlock()
	// 一个事务只办理一家企业。
	if held != nil && held.tenant != tenant {
		return nil, ErrPurgePending
	}
	if held != nil {
		return held, nil
	}
	return g.open(ctx, tx, tenant)
}

// open 取得文件锁并核对。记录核不过时不留下任何占用。
func (g *PurgeLedger) open(ctx context.Context, tx *ent.Tx, tenant int64) (*ledgerTurn, error) {
	l, err := g.store.Lock(ctx, tenant)
	if err != nil {
		return nil, g.blocked(tenant, err)
	}
	t := &ledgerTurn{Log: l, tenant: tenant}
	if err = g.prepare(ctx, tx, t); err != nil {
		return nil, errors.Join(g.blocked(tenant, err), l.Close())
	}
	g.hold(tx, t)
	return t, nil
}

// prepare 遗留事件有了结论才允许读取水位。一致性每个进程核对一次，失败不缓存。
func (g *PurgeLedger) prepare(ctx context.Context, tx *ent.Tx, t *ledgerTurn) error {
	if err := g.settle(ctx, tx, t); err != nil {
		return err
	}
	g.mu.Lock()
	same := g.known[t.tenant] == t.Mark()
	g.mu.Unlock()
	if same {
		return nil
	}
	// 核对通过后才缓存，并允许同一原因再次报告。
	if err := g.consistent(ctx, tx, t); err != nil {
		return err
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	g.known[t.tenant] = t.Mark()
	delete(g.warned, t.tenant)
	return nil
}

// hold 记录随事务结束放开。提交成功才算生效，回滚成功才算退回。
func (g *PurgeLedger) hold(tx *ent.Tx, t *ledgerTurn) {
	g.mu.Lock()
	g.turns[tx] = t
	g.mu.Unlock()
	// 两个钩子都登记在事务上，事务怎样结束都会放锁。
	tx.OnCommit(func(next ent.Committer) ent.Committer { return g.committed(tx, next) })
	tx.OnRollback(func(next ent.Rollbacker) ent.Rollbacker { return g.rolledBack(tx, next) })
}

// committed 提交成功才补记生效。提交报错时结果不明，不在这里下结论。
func (g *PurgeLedger) committed(tx *ent.Tx, next ent.Committer) ent.Committer {
	return ent.CommitFunc(func(ctx context.Context, current *ent.Tx) error {
		err := next.Commit(ctx, current)
		if err == nil {
			g.finish(tx, (*purgelog.Log).Keep)
		}
		return err
	})
}

// rolledBack 回滚成功才补记退回。回滚报错时只放锁，事件保持未定。
func (g *PurgeLedger) rolledBack(tx *ent.Tx, next ent.Rollbacker) ent.Rollbacker {
	return ent.RollbackFunc(func(ctx context.Context, current *ent.Tx) error {
		err := next.Rollback(ctx, current)
		if err != nil {
			g.finish(tx, nil)
			return err
		}
		g.finish(tx, (*purgelog.Log).Void)
		return nil
	})
}

// finish 补记结论并放锁。补记失败时事件保持未定，下次按库内事实判定。
func (g *PurgeLedger) finish(tx *ent.Tx, settle func(*purgelog.Log) error) {
	g.mu.Lock()
	t := g.turns[tx]
	delete(g.turns, tx)
	g.mu.Unlock()
	if t == nil {
		return
	}
	// 补记失败只写日志，不改变数据库已经得出的结果。
	if settle != nil && len(t.Pending()) > 0 {
		if err := settle(t.Log); err != nil {
			log.Printf("PER_PURGE_LEDGER_UNSETTLED tenant=%d %v", t.tenant, err)
		}
	}
	if err := t.Close(); err != nil {
		log.Printf("PER_PURGE_LEDGER_CLOSE tenant=%d %v", t.tenant, err)
	}
}

// blocked 统一为待处理，同一原因只写一次日志。
func (g *PurgeLedger) blocked(tenant int64, err error) error {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.warned[tenant] != err.Error() {
		g.warned[tenant] = err.Error()
		log.Printf("PER_PURGE_LEDGER_BLOCKED tenant=%d %v", tenant, err)
	}
	return errors.Join(ErrPurgePending, err)
}

// ledgerRepeated 同一版本的同一批只能写一次，同一用途的同一版只能撤回一次。
func ledgerRepeated(rows []purgelog.Event, e PurgeEvent) bool {
	next := ledgerEvent(e)
	for _, v := range rows {
		if v.ID != next.ID || v.UID != next.UID {
			continue
		}
		if v.Epoch > 0 && v.Epoch == next.Epoch && v.Version == next.Version && v.Stage == next.Stage && v.Part == next.Part {
			return true
		}
		// 用途按编号和版本比对，与代次无关。
		for _, use := range next.Revoked {
			if slices.Contains(v.Revoked, use) {
				return true
			}
		}
	}
	return false
}

// ledgerEvent 只取编号和版本，企业由文件本身决定。
func ledgerEvent(e PurgeEvent) purgelog.Event {
	out := purgelog.Event{ID: e.Key.ID, UID: e.Key.UID, Item: e.Key.Item, Epoch: e.Key.Epoch, Version: e.Version,
		Stage: e.Stage, Part: e.Part, Total: e.Total, Through: e.Through}
	for _, u := range e.Revoked {
		out.Revoked = append(out.Revoked, purgelog.Use{ID: u.ID, Version: u.Version})
	}
	return out
}

// purgeEventOf 还原为清除链使用的事件。
func purgeEventOf(tenant int64, e purgelog.Event) PurgeEvent {
	out := PurgeEvent{Part: e.Part, Total: e.Total, Through: e.Through, Version: e.Version, Stage: e.Stage,
		Key: per.PurgeKey{Tenant: tenant, ID: e.ID, UID: e.UID, Item: e.Item, Epoch: e.Epoch}}
	for _, u := range e.Revoked {
		out.Revoked = append(out.Revoked, PurgeUse{Tenant: tenant, ID: u.ID, Version: u.Version})
	}
	return out
}
