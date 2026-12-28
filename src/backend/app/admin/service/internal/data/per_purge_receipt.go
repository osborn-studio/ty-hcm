// 清除事件回读绑定不可变对象、顺序和实际撤权内容，历史撤用不能借用新封底的回执。
package data

import (
	"context"
	"fmt"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/per"
	"slices"
)

// PurgeReceipt 新增批次须指定全部字段。历史检索限对象及版次，查同代唯一封底时允许版本为零。
type PurgeReceipt struct {
	Key     per.PurgeKey // 对象与代次
	Version int64        // 原行版本
	Stage   string       // 阶段
	Part    int          // 本批序号
	Total   int          // 事件总批数
	Through int64        // 该批水位
	Digest  string       // 本批内容摘要
}

// Receipt 显式编码含 UID 的完整对象身份，按锁定的用途顺序计算摘要。
func (e PurgeEvent) Receipt() PurgeReceipt {
	k := e.Key
	body := fmt.Sprintf("%d/%d/%q/%q/%d/%d/%q/%d/%d/%d/%v", k.Tenant, k.ID, k.UID, k.Item, k.Epoch, e.Version, e.Stage, e.Part, e.Total, e.Through, e.Revoked)
	return PurgeReceipt{k, e.Version, e.Stage, e.Part, e.Total, e.Through, sumText([]byte(body))}
}

// readBatches 读回原始事件，不接受以某版本存在代替实际撤权清单。
func readBatches(ctx context.Context, tx *ent.Tx, j PurgeJournal, q PurgeReceipt) ([]PurgeEvent, error) {
	rows, err := j.Confirm(ctx, tx, q)
	if err != nil || len(rows) == 0 {
		return nil, ErrPurgePending
	}
	// 一个清除代次恰有一次封底，只允许此阶段按代次反查。
	if q.Version == 0 && q.Stage == "SEALED" && q.Key.Epoch > 0 {
		q.Version = rows[0].Version
	}
	last, err := j.Current(ctx, tx, q.Key.Tenant)
	if err != nil || rows[len(rows)-1].Through > last {
		return nil, ErrPurgePending
	}
	// 同一零代行版可能分多次撤用，每次事件各自核齐批数。
	for i, e := range rows {
		if !purgeEventValid(e) || e.Key != q.Key || e.Version != q.Version || q.Stage != "" && e.Stage != q.Stage || !validBatch(rows, i) {
			return nil, ErrPurgePending
		}
	}
	if rows[len(rows)-1].Part != rows[len(rows)-1].Total {
		return nil, ErrPurgePending
	}
	return rows, nil
}

// validBatch 同一组内水位必须相邻，不同组只能在完整事件后开始。
func validBatch(rows []PurgeEvent, i int) bool {
	e := rows[i]
	if e.Part < 1 || e.Total < e.Part || e.Through <= 0 || len(e.Revoked) > 16 || e.Part < e.Total && len(e.Revoked) != 16 {
		return false
	}
	if i == 0 {
		return e.Part == 1
	}
	prev := rows[i-1]
	if e.Part == 1 {
		return e.Key.Epoch == 0 && prev.Part == prev.Total && prev.Through < e.Through
	}
	return e.Part == prev.Part+1 && e.Total == prev.Total && e.Stage == prev.Stage && e.Through == prev.Through+1
}

// confirmState 重试只能消费当前状态对应的连续证据。
func (p *purgeTxn) confirmState(ctx context.Context) error {
	rows, err := readBatches(ctx, p.Tx, p.repo.Journal, PurgeReceipt{Key: p.key, Version: p.row.Version})
	if err != nil {
		return err
	}
	stage := rows[0].Stage
	if stage != p.row.EraseState && !(stage == "REFUSED" && p.row.EraseState == "SEALED") {
		return ErrPurgePending
	}
	return nil
}

// checkPrior 封底前对照全部历史撤权原版，迁出件另走迁出核验。
func (p *purgeTxn) checkPrior(ctx context.Context, rows []*ent.HcmPerRetention) error {
	if p.repo.Journal == nil || p.archive != nil {
		return nil
	}
	var prior []PurgeUse
	for _, v := range rows {
		if v.State == "CLOSED" {
			prior = append(prior, PurgeUse{v.TenantID, v.ID, v.Version - 1})
		}
	}
	return verifyPrior(ctx, p.Tx, p.repo.Journal, priorProof{p.key, p.row.Version, prior})
}

// priorProof 一次读取同版封底之前的所有独立撤用。
type priorProof struct {
	key     per.PurgeKey // 零代原件
	version int64        // 封底前行版
	uses    []PurgeUse   // 历史原版清单
}

// verifyPrior 按用途与版本消耗凭证，缺一、多一、重复均拒绝。
func verifyPrior(ctx context.Context, tx *ent.Tx, j PurgeJournal, proof priorProof) error {
	if len(proof.uses) == 0 {
		return nil
	}
	rows, err := readBatches(ctx, tx, j, PurgeReceipt{Key: proof.key, Version: proof.version})
	if err != nil {
		return err
	}
	// 先排除历史清单本身重复，再与库外记录逐项比对。
	want := map[PurgeUse]bool{}
	for _, use := range proof.uses {
		want[use] = true
	}
	if len(want) != len(proof.uses) {
		return ErrPurgePending
	}
	return consumePrior(rows, want)
}

// consumePrior 仅接受尚未被本次核销的原撤用版本。
func consumePrior(rows []PurgeEvent, want map[PurgeUse]bool) error {
	for _, e := range rows {
		if e.Stage != "CLOSED" && e.Stage != "MIXED" {
			return ErrPurgePending
		}
		for _, use := range e.Revoked {
			if !want[use] {
				return ErrPurgePending
			}
			delete(want, use)
		}
	}
	// 有剩余说明至少一项既往撤权缺少独立凭证。
	if len(want) != 0 {
		return ErrPurgePending
	}
	return nil
}

// VerifyJournal 签名清单与独立副本的历史、封闭和清除内容均须相符。
func (v RestoreProof) VerifyJournal(ctx context.Context, tx *ent.Tx, j PurgeJournal) error {
	key := v.Seal.Key
	key.Epoch = 0
	if err := verifyPrior(ctx, tx, j, priorProof{key, v.Seal.Version - 1, v.Prior}); err != nil {
		return err
	}
	// 回执必须在封底之后，并且不超过已验签的企业水位。
	var last int64
	for _, e := range []PurgeEvent{v.Seal, v.Receipt} {
		batches, err := readBatches(ctx, tx, j, PurgeReceipt{Key: e.Key, Version: e.Version, Stage: e.Stage})
		if err != nil || batches[0].Through <= last {
			return ErrPurgePending
		}
		// 按分批顺序重建签名中的完整撤用清单。
		last = batches[len(batches)-1].Through
		if !slices.Equal(batchUses(batches), e.Revoked) || last > v.Through {
			return ErrPurgePending
		}
	}
	return nil
}

// batchUses 只在连续序号和批数核对完后重建原顺序。
func batchUses(batches []PurgeEvent) []PurgeUse {
	var got []PurgeUse
	for _, b := range batches {
		got = append(got, b.Revoked...)
	}
	return got
}
