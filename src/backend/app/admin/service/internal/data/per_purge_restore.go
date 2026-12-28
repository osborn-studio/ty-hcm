// 隔离还原只消费快照外已核清单。单件成功不代表企业可以解除隔离。
package data

import (
	"context"

	"go-wind-admin/app/admin/service/internal/cleanup"
	"go-wind-admin/app/admin/service/internal/data/ent"
	s "go-wind-admin/app/admin/service/internal/data/ent/hcmpersecret"
	"go-wind-admin/app/admin/service/internal/per"
)

// RestoreProof 由独立保管方从本次快照起连续核验，清除事件与撤权清单均来自库外。
type RestoreProof struct {
	Through int64      // 已核连续事件水位，必须与外部最新进度一致
	Prior   []PurgeUse // 本次封底件前已经撤权的原用途及版本
	Seal    PurgeEvent // 原封闭事件
	Receipt PurgeEvent // 同一库内件已清除的原回执
}

// PurgeRecovery 恢复任务独立注入核验方，不能从待恢复库自行声明已追平。
type PurgeRecovery struct {
	Repo   PurgeRepo                                                          // 原业务锁、清单守卫、计期与防重回执
	Latest func(context.Context, *ent.Tx, per.PurgeKey) (RestoreProof, error) // 锁内重核隔离、连续性和事件身份
}

// Reclean 先单独提交撤权，再重取锁和水位做库内复清，不接受外置对象或未知结果。
func (j PurgeRecovery) Reclean(ctx context.Context, key per.PurgeKey) error {
	if j.Latest == nil || key.Epoch != 1 || !j.Repo.available(key) {
		return errSecret
	}
	// 回放只读已签发的连续事件，不重复追加原撤权和回执。
	j.Repo.replay = true
	j.Repo.Record = PurgeVerifyRecord(j.Repo.Journal)
	row, err := j.Repo.Store.DB.HcmPerSecret.Query().Where(s.TenantID(key.Tenant), s.ID(key.ID), s.UID(key.UID), s.Item(key.Item)).Select(s.FieldEraseEpoch).Only(ctx)
	if err != nil {
		return errSecret
	}
	// 初读仅用于选取代次，后续事务均须在企业锁内重验。
	if row.EraseEpoch == 0 {
		if err = j.replay(ctx, key); err != nil {
			return err
		}
	}
	return j.finish(ctx, key)
}

// replay 还原时以已经生效的撤权为准，不因旧快照中的延期或在职事实恢复旧读。
func (j PurgeRecovery) replay(ctx context.Context, key per.PurgeKey) error {
	original := key
	original.Epoch = 0
	p, err := j.Repo.locked(ctx, original)
	if err != nil {
		return err
	}
	defer cleanup.Finish(p.Rollback)
	// 仅对确实早于封闭的快照重放原事件。
	if p.row.EraseState != "OPEN" && p.archive == nil {
		return errSecret
	}
	revoke, err := j.pending(ctx, p, key)
	if err != nil {
		return err
	}
	if p.archive != nil && !p.archiveDue(ctx) {
		return errSecret
	}
	return p.seal(ctx, purgePlan{ready: true, revoke: revoke})
}

// finish 两阶段之间有新暂缓或更正时，保留封闭状态并继续隔离。
func (j PurgeRecovery) finish(ctx context.Context, key per.PurgeKey) error {
	p, err := j.Repo.locked(ctx, key)
	if err != nil {
		return err
	}
	defer cleanup.Finish(p.Rollback)
	revoke, err := j.pending(ctx, p, key)
	if err != nil || len(revoke) != 0 {
		return errSecret
	}
	// 已清除的行也必须证明所有原用途均已关闭。
	if p.row.EraseState == "PURGED" {
		return nil
	}
	if p.row.EraseState != "SEALED" {
		return errSecret
	}
	// prepare 重算当前全部用途和暂缓，载体限库内，不产生外删意图。
	order, err := p.prepare(ctx)
	if err != nil || order.Action != per.PurgeDone {
		return errSecret
	}
	return nil
}

// pending 核对还原库中真实存在的全部用途，禁止按人或按字段笼统撤权。
func (j PurgeRecovery) pending(ctx context.Context, p *purgeTxn, key per.PurgeKey) ([]PurgeUse, error) {
	// 生产守卫不预置保全结果。只有真实的锁内复核才能解除混件阻断。
	if p.scope.Mixed {
		if _, err := p.inspect(ctx); err != nil {
			return nil, err
		}
	}
	if p.row.ObjectKey != nil || !p.scope.Ready() {
		return nil, errSecret
	}
	// 原件版本及已签发清单必须和独立流水相符。
	proof, err := j.Latest(ctx, p.Tx, key)
	if err != nil || !proof.matches(key, p.row) {
		return nil, errSecret
	}
	if err = proof.VerifyJournal(ctx, p.Tx, p.repo.Journal); err != nil {
		return nil, err
	}
	return p.replayUses(ctx, proof)
}

// replayUses 核对该件全部历史用途，不能用其他对象的撤用清单替代。
func (p *purgeTxn) replayUses(ctx context.Context, proof RestoreProof) ([]PurgeUse, error) {
	rows, err := lockedUses(ctx, p.Tx, p.key.Tenant, []int64{p.key.ID})
	if err != nil || len(rows) == 0 {
		return nil, errSecret
	}
	// 迁出原件的用途创建即封闭，不能套用普通撤权前版。
	if p.archive != nil {
		return nil, p.archiveReplay(rows, proof)
	}
	if len(rows) != len(proof.Prior)+len(proof.Seal.Revoked) {
		return nil, errSecret
	}
	return proof.missing(rows)
}

// matches 库内封闭到回执之间只能有一次版本递增，不套用其他代或失联回执。
func (v RestoreProof) matches(key per.PurgeKey, row *ent.HcmPerSecret) bool {
	if v.Through <= 0 || v.Seal.Key != key || v.Receipt.Key != key {
		return false
	}
	if v.Seal.Stage != "SEALED" || v.Receipt.Stage != "PURGED" || v.Seal.Version <= 1 || v.Receipt.Version != v.Seal.Version+1 {
		return false
	}
	// 只允许快照处在原件、已封或已清三个已知位置。
	switch row.EraseState {
	case "OPEN":
		return row.Version == v.Seal.Version-1
	case "SEALED":
		if row.EraseEpoch == 0 {
			return row.Version == v.Seal.Version-1
		}
		return row.Version == v.Seal.Version
	case "PURGED":
		return row.Version == v.Receipt.Version
	}
	return false
}

// missing 只补尚未回放的撤权，所有已封用途也要与原清单逐版核实。
func (v RestoreProof) missing(rows []*ent.HcmPerRetention) ([]PurgeUse, error) {
	expected := v.expected()
	var revoke []PurgeUse
	for _, row := range rows {
		k := PurgeUse{row.TenantID, row.ID, row.Version}
		// 原撤权事务恰好将用途升一版。
		if row.State == "CLOSED" && row.ClosedAt != nil {
			k.Version--
		} else if row.State == "OPEN" && row.ClosedAt == nil {
			revoke = append(revoke, k)
		} else {
			return nil, errSecret
		}
		if k.Version <= 0 || !expected[k] {
			return nil, errSecret
		}
		delete(expected, k)
	}
	return revoke, nil
}

// expected 合并先前逐份撤权和封底件时的最后撤权。
func (v RestoreProof) expected() map[PurgeUse]bool {
	expected := make(map[PurgeUse]bool)
	for _, k := range v.Prior {
		expected[k] = true
	}
	for _, k := range v.Seal.Revoked {
		expected[k] = true
	}
	return expected
}
