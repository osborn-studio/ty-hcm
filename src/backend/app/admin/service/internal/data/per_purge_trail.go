// 重试与复清逐版核实同一件的封底、删除意图、回封与最终回执。
package data

import (
	"context"
	"slices"

	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/per"
)

// purgeTrail 同代只允许首次封底撤权，后续每步只升一版。
type purgeTrail struct {
	seal PurgeEvent // 合并封底各批，保留首批水位
	last PurgeEvent // 最新已核事件
}

// readTrail 按水位一次回读整代，防止只查当前状态漏掉历史缺口。
func readTrail(ctx context.Context, tx *ent.Tx, j PurgeJournal, key per.PurgeKey) (purgeTrail, error) {
	rows, err := j.Confirm(ctx, tx, PurgeReceipt{Key: key})
	if err != nil || len(rows) == 0 || rows[0].Stage != "SEALED" || rows[0].Version <= 1 {
		return purgeTrail{}, ErrPurgePending
	}
	latest, err := j.Current(ctx, tx, key.Tenant)
	if err != nil || rows[len(rows)-1].Through > latest {
		return purgeTrail{}, ErrPurgePending
	}
	// 同版封底必须批数齐全，后续投递按序逐版核实。
	return assembleTrail(key, rows)
}

// assembleTrail 不接受异件、重复封底或夹杂了其他版次的批次。
func assembleTrail(key per.PurgeKey, rows []PurgeEvent) (purgeTrail, error) {
	t := purgeTrail{seal: rows[0]}
	if t.seal.Total < 1 || t.seal.Total > len(rows) {
		return purgeTrail{}, ErrPurgePending
	}
	for i, e := range rows {
		if e.Key != key || !purgeEventValid(e) || !t.advance(rows, i) {
			return purgeTrail{}, ErrPurgePending
		}
		t.last = e
	}
	t.seal.Revoked = batchUses(rows[:t.seal.Total])
	return t, nil
}

// advance 后续阶段必须由上一版进入，水位严格递增。
func (t purgeTrail) advance(rows []PurgeEvent, i int) bool {
	e := rows[i]
	if i < t.seal.Total {
		return e.Version == t.seal.Version && e.Stage == "SEALED" && e.Total == t.seal.Total && validBatch(rows, i)
	}
	if e.Version != t.last.Version+1 || e.Through <= t.last.Through || e.Part != 1 || e.Total != 1 || len(e.Revoked) != 0 {
		return false
	}
	// 已拒绝的请求先回封，重新投递之前不能核销。
	return t.follows(e.Stage)
}

// follows 库内清除可由首次封底直达，外置回封必须有前一版意图。
func (t purgeTrail) follows(stage string) bool {
	switch t.last.Stage {
	case "SEALED":
		return stage == "DELETING" || stage == "PURGED"
	case "DELETING":
		return stage == "REFUSED" || stage == "PURGED"
	case "REFUSED":
		return stage == "DELETING"
	}
	return false
}

// confirmState 隔离复清时库外已有最终回执，其他重试必须精确匹配本版。
func (p *purgeTxn) confirmState(ctx context.Context) error {
	t, err := readTrail(ctx, p.Tx, p.repo.Journal, p.key)
	if err != nil {
		return err
	}
	e := t.last
	if p.repo.replay && p.row.EraseState == "SEALED" && e.Stage == "PURGED" {
		e = t.seal
	}
	if e.Version != p.row.Version || e.Stage != p.row.EraseState && (e.Stage != "REFUSED" || p.row.EraseState != "SEALED") {
		return ErrPurgePending
	}
	return p.confirmRevoked(ctx, t.seal)
}

// confirmRevoked 首次封底和零代撤权必须不重不漏地覆盖当前每份前版。
func (p *purgeTxn) confirmRevoked(ctx context.Context, seal PurgeEvent) error {
	rows, err := lockedUses(ctx, p.Tx, p.key.Tenant, []int64{p.key.ID})
	if err != nil || len(rows) == 0 {
		return ErrPurgePending
	}
	if p.archive != nil {
		return p.archiveReplay(rows, RestoreProof{Seal: seal})
	}
	prior, err := priorUses(rows, seal.Revoked)
	if err != nil {
		return err
	}
	// 封底已经撤完全部用途时也要排除零代重复撤权。
	key := p.key
	key.Epoch = 0
	last, err := verifyPrior(ctx, p.Tx, p.repo.Journal, priorProof{key, seal.Version - 1, prior})
	if err != nil || last >= seal.Through {
		return ErrPurgePending
	}
	return nil
}

// priorUses 扣除封底批次后，仅余下的前版可由历史撤权证明。
func priorUses(rows []*ent.HcmPerRetention, revoked []PurgeUse) ([]PurgeUse, error) {
	want := make(map[PurgeUse]bool, len(rows))
	for _, r := range rows {
		if r.State != "CLOSED" || r.ClosedAt == nil || r.Version <= 1 {
			return nil, ErrPurgePending
		}
		want[PurgeUse{r.TenantID, r.ID, r.Version - 1}] = true
	}
	// 同版重复或多出一份均须拒绝。
	for _, u := range revoked {
		if !want[u] {
			return nil, ErrPurgePending
		}
		delete(want, u)
	}
	var prior []PurgeUse
	for u := range want {
		prior = append(prior, u)
	}
	return prior, nil
}

// confirmWritten 自定义记录器成功后仍要独立回读本次封底或核销。
func (p *purgeTxn) confirmWritten(ctx context.Context, event PurgeEvent) error {
	t, err := readTrail(ctx, p.Tx, p.repo.Journal, p.key)
	if err != nil || t.last.Stage != event.Stage || t.last.Version != event.Version {
		return ErrPurgePending
	}
	if event.Stage == "SEALED" && !slices.Equal(t.seal.Revoked, event.Revoked) {
		return ErrPurgePending
	}
	return p.confirmRevoked(ctx, t.seal)
}
