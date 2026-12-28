// 清除事件回读绑定不可变对象、顺序和实际撤权内容，历史撤用不能借用新封底的回执。
package data

import (
	"context"
	"fmt"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/per"
	"slices"
)

// PurgeReceipt 新增批次须指定全部字段。历史检索限对象及版次，查同代历史时版本为零。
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

// checkPrior 封底前对照全部历史撤权原版，迁出件另走迁出核验。
func (p *purgeTxn) checkPrior(ctx context.Context, rows []*ent.HcmPerRetention) error {
	if p.archive != nil {
		return nil
	}
	var prior []PurgeUse
	for _, v := range rows {
		if v.State == "CLOSED" {
			prior = append(prior, PurgeUse{v.TenantID, v.ID, v.Version - 1})
		}
	}
	_, err := verifyPrior(ctx, p.Tx, p.repo.Journal, priorProof{p.key, p.row.Version, prior})
	return err
}

// priorProof 一次读取同版封底之前的所有独立撤用。
type priorProof struct {
	key     per.PurgeKey // 零代原件
	version int64        // 封底前行版
	uses    []PurgeUse   // 历史原版清单
}

// verifyPrior 历史原版必须恰好覆盖指定清单，末批水位供核对首次封底。
func verifyPrior(ctx context.Context, tx *ent.Tx, j PurgeJournal, proof priorProof) (int64, error) {
	rows, err := priorBatches(ctx, tx, j, proof)
	if err != nil || len(rows) == 0 {
		return 0, err
	}
	want := map[PurgeUse]bool{}
	for _, use := range proof.uses {
		want[use] = true
	}
	// 同一用途前版只允许撤回一次。
	if len(want) != len(proof.uses) {
		return 0, ErrPurgePending
	}
	return rows[len(rows)-1].Through, consumePrior(rows, want)
}

// priorBatches 当前没有历史份额也要排除多记和重记的撤权。
func priorBatches(ctx context.Context, tx *ent.Tx, j PurgeJournal, proof priorProof) ([]PurgeEvent, error) {
	if j == nil || proof.version < 1 {
		return nil, ErrPurgePending
	}
	q := PurgeReceipt{Key: proof.key, Version: proof.version}
	if len(proof.uses) > 0 {
		return readBatches(ctx, tx, j, q)
	}
	// 空清单只有在副本明确回读为空时才成立。
	rows, err := j.Confirm(ctx, tx, q)
	if err != nil || len(rows) != 0 {
		return nil, ErrPurgePending
	}
	return nil, nil
}

// consumePrior 仅接受尚未被本次核销的原撤用版本。
func consumePrior(rows []PurgeEvent, want map[PurgeUse]bool) error {
	for _, e := range rows {
		if len(e.Revoked) == 0 || e.Stage != "CLOSED" && e.Stage != "MIXED" {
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
	last, err := verifyPrior(ctx, tx, j, priorProof{key, v.Seal.Version - 1, v.Prior})
	if err != nil {
		return err
	}
	// 库内复清只接受唯一封底和紧随的清除回执。
	t, err := readTrail(ctx, tx, j, v.Seal.Key)
	if err != nil || t.seal.Through <= last || t.last.Through > v.Through || t.seal.Version != v.Seal.Version ||
		t.last.Stage != "PURGED" || t.last.Version != v.Receipt.Version || t.last.Version != t.seal.Version+1 ||
		!slices.Equal(t.seal.Revoked, v.Seal.Revoked) || len(v.Receipt.Revoked) != 0 {
		return ErrPurgePending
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
