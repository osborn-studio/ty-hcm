// 首次启用、恢复清单和恢复收尾只由维护命令调用，运行中的服务不调用写入部分。
package data

import (
	"context"
	"crypto/rand"
	"encoding/json/v2"
	"errors"

	"go-wind-admin/app/admin/service/internal/cleanup"
	"go-wind-admin/app/admin/service/internal/data/ent"
	ev "go-wind-admin/app/admin/service/internal/data/ent/hcmevent"
	u "go-wind-admin/app/admin/service/internal/data/ent/hcmperretention"
	s "go-wind-admin/app/admin/service/internal/data/ent/hcmpersecret"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmtenantguard"
	"go-wind-admin/app/admin/service/internal/purgelog"
)

// ledgerEventCode 库内登记的事件类型，只存记录编号。
const ledgerEventCode = "PER_PURGE_JOURNAL"

// 恢复收尾和清单核对的固定错误。
var (
	errLedgerAlive = errors.New("仍有已清除的资料没有再次清除")
	errLedgerMoved = errors.New("清除记录在签名之后又有变化，须重新导出和签名")
)

// ledgerDetails 登记内容。
type ledgerDetails struct {
	Mark string `json:"mark"` // 记录编号
}

// LedgerStatus 供保管人和另存的记录核对。
type LedgerStatus struct {
	Water int64  // 当前水位
	No    int64  // 最后行号
	Sum   string // 最后校验值
	Alive int    // 记录里已清除、库里却还在的件数
}

// ledgerTx 先锁企业控制行，与清除、暂缓和更正使用同一把锁。
func ledgerTx(ctx context.Context, db *ent.Client, tenant int64, run func(*ent.Tx) error) error {
	tx, err := db.Tx(ctx)
	if err != nil {
		return errSecretFault
	}
	defer cleanup.Finish(tx.Rollback)
	if _, err = tx.HcmTenantGuard.Query().Where(hcmtenantguard.ID(tenant)).ForUpdate().Only(ctx); err != nil {
		return errSecretFault
	}
	// 回调成功才提交，提交结果不明时按失败处理。
	if err = run(tx); err != nil {
		return err
	}
	if tx.Commit() != nil {
		return errSecretFault
	}
	return nil
}

// ledgerMark 读取库内登记的记录编号。没有登记返回空，多份或内容不明都算错误。
func ledgerMark(ctx context.Context, tx *ent.Tx, tenant int64) (string, error) {
	rows, err := tx.HcmEvent.Query().Where(ev.TenantID(tenant), ev.EventCode(ledgerEventCode)).Limit(2).All(ctx)
	if err != nil {
		return "", errSecretFault
	}
	if len(rows) == 0 {
		return "", nil
	}
	var d ledgerDetails
	if len(rows) > 1 || json.Unmarshal(rows[0].Details, &d) != nil || d.Mark == "" {
		return "", errLedgerOther
	}
	return d.Mark, nil
}

// saveLedgerMark 登记后才能日常使用。
func saveLedgerMark(ctx context.Context, tx *ent.Tx, tenant int64, mark string) error {
	raw, err := json.Marshal(ledgerDetails{Mark: mark})
	if err != nil {
		return errSecretFault
	}
	return tx.HcmEvent.Create().SetTenantID(tenant).SetTraceID(rand.Text()).SetObjectKey("per-purge-journal").
		SetEventCode(ledgerEventCode).SetActorKey("maintenance").SetOutcome("COMPLETED").SetDetails(raw).Exec(ctx)
}

// RegisterPurgeLedger 首次启用一家企业的清除记录。已启用且相符时返回否，丢失或换了文件时拒绝。
func RegisterPurgeLedger(ctx context.Context, db *ent.Client, store *purgelog.Store, tenant int64) (bool, error) {
	created := false
	err := ledgerTx(ctx, db, tenant, func(tx *ent.Tx) error {
		mark, err := ledgerMark(ctx, tx, tenant)
		if err != nil {
			return err
		}
		// 库里已经登记过，只核对不重建。
		if mark != "" {
			return sameLedger(ctx, store, tenant, mark)
		}
		created = true
		return startLedger(ctx, tx, store, tenant)
	})
	return created && err == nil, err
}

// startLedger 库里有清除痕迹却没有登记，说明库或记录不是原来的那一份，不能当成首次。
func startLedger(ctx context.Context, tx *ent.Tx, store *purgelog.Store, tenant int64) error {
	used, err := ledgerHistory(ctx, tx, tenant)
	if err != nil {
		return err
	}
	if used {
		return purgelog.ErrLost
	}
	mark, err := firstLedger(ctx, store, tenant)
	if err != nil {
		return err
	}
	return saveLedgerMark(ctx, tx, tenant, mark)
}

// sameLedger 已登记时文件必须还在，且就是原来那一份。
func sameLedger(ctx context.Context, store *purgelog.Store, tenant int64, mark string) error {
	l, err := store.Lock(ctx, tenant)
	if errors.Is(err, purgelog.ErrAbsent) {
		return purgelog.ErrLost
	}
	if err != nil {
		return err
	}
	if l.Mark() != mark {
		err = errLedgerOther
	}
	return errors.Join(err, l.Close())
}

// ledgerHistory 普通资料只要进过清除流程，就不是首次启用。
func ledgerHistory(ctx context.Context, tx *ent.Tx, tenant int64) (bool, error) {
	sealed, err := tx.HcmPerSecret.Query().Where(s.TenantID(tenant), s.EraseEpochGT(0), notArchived(s.FieldID)).Exist(ctx)
	if err != nil || sealed {
		return sealed, err
	}
	return tx.HcmPerRetention.Query().Where(u.TenantID(tenant), u.State("CLOSED"), notArchived(u.FieldSecretID)).Exist(ctx)
}

// firstLedger 新建记录，或接着补登上次只写了文件的首次启用。
func firstLedger(ctx context.Context, store *purgelog.Store, tenant int64) (string, error) {
	l, err := store.Create(ctx, tenant)
	if errors.Is(err, purgelog.ErrExists) {
		l, err = store.Lock(ctx, tenant)
	}
	if err != nil {
		return "", err
	}
	// 文件里已有事件而库没有登记，说明库是旧的，要走恢复。
	if no, _ := l.Tail(); no != 1 {
		err = errLedgerStale
	}
	return l.Mark(), errors.Join(err, l.Close())
}

// Status 按日常规则核对一次，并统计记录里已清除、库里却还在的件数。
func (g *PurgeLedger) Status(ctx context.Context, db *ent.Client, tenant int64) (LedgerStatus, error) {
	var out LedgerStatus
	err := ledgerTx(ctx, db, tenant, func(tx *ent.Tx) error {
		t, err := g.turn(ctx, tx, tenant)
		if err != nil {
			return err
		}
		alive, err := ledgerAlive(ctx, tx, t)
		out.Water, out.Alive = t.Water(), len(alive)
		out.No, out.Sum = t.Tail()
		return err
	})
	return out, err
}

// PurgeLedgerBehind 只读判断数据库是否比记录旧。上次中断留下的未定事件不算，由日常任务判定。
func PurgeLedgerBehind(ctx context.Context, db *ent.Client, store *purgelog.Store, tenant int64) (bool, error) {
	behind := false
	err := ledgerTx(ctx, db, tenant, func(tx *ent.Tx) error {
		l, err := store.Lock(ctx, tenant)
		if err != nil {
			return err
		}
		behind, err = ledgerBehind(ctx, tx, &ledgerTurn{Log: l, tenant: tenant})
		return errors.Join(err, l.Close())
	})
	return behind, err
}

// ledgerBehind 已经有结论的事件在库里看不到，说明启用了旧备份。
func ledgerBehind(ctx context.Context, tx *ent.Tx, t *ledgerTurn) (bool, error) {
	open := map[int64]bool{}
	for _, e := range t.Pending() {
		open[e.Through] = true
	}
	// 一次读出全部相关资料再逐条对照。
	events := t.Active()
	f, err := loadLedgerFacts(ctx, tx, t.tenant, events)
	if err != nil {
		return false, err
	}
	for _, e := range events {
		state := f.state(e)
		if !open[e.Through] && (state == ledgerBefore || state == ledgerOlder) {
			return true, nil
		}
	}
	return false, nil
}

// Verify 记录的最后一行仍是签名时的那一行，才算最新。
func (g *PurgeLedger) Verify(ctx context.Context, db *ent.Client, tenant int64, want LedgerStatus) error {
	return ledgerTx(ctx, db, tenant, func(tx *ent.Tx) error {
		t, err := g.turn(ctx, tx, tenant)
		if err != nil {
			return err
		}
		if no, sum := t.Tail(); no != want.No || sum != want.Sum {
			return errLedgerMoved
		}
		return nil
	})
}

// ledgerAlive 找出记录里已清除、库里却还在的资料，返回各自的清除事件。
func ledgerAlive(ctx context.Context, tx *ent.Tx, t *ledgerTurn) ([]purgelog.Event, error) {
	var purged, alive []purgelog.Event
	for _, e := range t.Active() {
		if e.Stage == "PURGED" {
			purged = append(purged, e)
		}
	}
	f, err := loadLedgerFacts(ctx, tx, t.tenant, purged)
	if err != nil {
		return nil, err
	}
	// 随机号不同的是另一份资料，不算。
	for _, e := range purged {
		if state := f.state(e); state != ledgerDone && state != ledgerGone {
			alive = append(alive, e)
		}
	}
	return alive, nil
}

// RestoreProofs 为恢复后的旧库列出需要再次清除的资料，只含编号和版本，须由保管人签名后使用。
func (g *PurgeLedger) RestoreProofs(ctx context.Context, db *ent.Client, tenant int64) ([]RestoreProof, error) {
	var out []RestoreProof
	if !g.restored {
		return nil, ErrPurgePending
	}
	err := ledgerTx(ctx, db, tenant, func(tx *ent.Tx) error {
		t, err := g.turn(ctx, tx, tenant)
		if err != nil {
			return err
		}
		// 水位取自同一次持锁期间，与清单对应同一时刻。
		alive, err := ledgerAlive(ctx, tx, t)
		if err != nil {
			return err
		}
		out = restoreProofs(t, alive)
		return nil
	})
	return out, err
}

// ledgerID 同一份资料的编号和随机号。
type ledgerID struct {
	id  int64  // 资料
	uid string // 随机号
}

// restoreProofs 从记录重建每件的历次撤回、封底和清除回执。
func restoreProofs(t *ledgerTurn, alive []purgelog.Event) []RestoreProof {
	group := map[ledgerID][]PurgeEvent{}
	for _, e := range t.Active() {
		k := ledgerID{e.ID, e.UID}
		group[k] = append(group[k], purgeEventOf(t.tenant, e))
	}
	out := make([]RestoreProof, 0, len(alive))
	for _, e := range alive {
		out = append(out, restoreProof(group[ledgerID{e.ID, e.UID}], purgeEventOf(t.tenant, e), t.Water()))
	}
	return out
}

// restoreProof 封底各批合并成一份，封底前的撤回取同版的零代事件。
func restoreProof(rows []PurgeEvent, receipt PurgeEvent, through int64) RestoreProof {
	p := RestoreProof{Through: through, Receipt: receipt, Seal: PurgeEvent{Key: receipt.Key, Stage: "SEALED"}}
	for _, e := range rows {
		if e.Key == receipt.Key && e.Stage == "SEALED" {
			p.Seal.Version = e.Version
			p.Seal.Revoked = append(p.Seal.Revoked, e.Revoked...)
		}
	}
	// 封底会让行版加一，前一版就是封底前最后一次撤回留下的行版。
	for _, e := range rows {
		if e.Key.Epoch == 0 && e.Version == p.Seal.Version-1 {
			p.Prior = append(p.Prior, e.Revoked...)
		}
	}
	return p
}

// FinishRestore 全部再次清除后收尾。旧库里没有体现的未完成事件作废，并补上库内登记。
func (g *PurgeLedger) FinishRestore(ctx context.Context, db *ent.Client, tenant int64) error {
	if !g.restored {
		return ErrPurgePending
	}
	return ledgerTx(ctx, db, tenant, func(tx *ent.Tx) error {
		t, err := g.turn(ctx, tx, tenant)
		if err != nil {
			return err
		}
		// 先写文件再登记。登记前中断时重新执行即可。
		if err = undoUnfinished(ctx, tx, t); err != nil {
			return err
		}
		mark, err := ledgerMark(ctx, tx, tenant)
		if err != nil || mark != "" {
			return err
		}
		return saveLedgerMark(ctx, tx, tenant, t.Mark())
	})
}

// undoUnfinished 已清除的必须都已清回。其余没有体现的事件作废后，资料按日常流程重新判断。
func undoUnfinished(ctx context.Context, tx *ent.Tx, t *ledgerTurn) error {
	events := t.Active()
	f, err := loadLedgerFacts(ctx, tx, t.tenant, events)
	if err != nil {
		return err
	}
	var waters []int64
	// 已清除却还在的，说明清单没有办完，不能收尾。
	for _, e := range events {
		switch state := f.state(e); {
		case state == ledgerDone || state == ledgerGone:
		case state == ledgerOdd:
			return errLedgerPending
		case e.Stage == "PURGED":
			return errLedgerAlive
		default:
			waters = append(waters, e.Through)
		}
	}
	return t.Undo(waters)
}
