// 0068 仅在内存保留测试快照外的连续回执，复清不得签发第二份。
package server_test

import (
	"context"
	"testing"

	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/per"
)

// copy68 仅服务一件合成证件，封底和清除各一批。
type copy68 struct {
	*journalServer56                   // 0056 的连续事件和位置核验夹具。
	f                *recordsLab67     // 本例受控资料。
	proof            data.RestoreProof // 首次封底及清除凭据。
	interrupt        bool              // 复清时模拟回执服务不可用。
}

// record 只有原库提交时才向库外副本追加，保留库内独立审计。
func (c *copy68) record(ctx context.Context, tx *ent.Tx, e data.PurgeEvent) error {
	if err := c.f.receipt68(ctx, tx, e); err != nil {
		return err
	}
	e.Part, e.Total, e.Through = 1, 1, c.latest+1
	n, err := c.Append(ctx, tx, e)
	if err != nil || n != e.Through {
		return data.ErrPurgePending
	}
	// 保存首次实际签发的水位，复清不得重算。
	c.proof.Through = n
	if e.Stage == "SEALED" {
		c.proof.Seal = e
	} else {
		c.proof.Receipt = e
	}
	return nil
}

// latest68 锁内核对库外水位并恢复本地事件索引，回执缺失时封读仍保留。
func (c *copy68) latest68(ctx context.Context, tx *ent.Tx, k per.PurgeKey) (data.RestoreProof, error) {
	proof := c.proof
	if k != proof.Seal.Key || proof.Through != c.latest {
		return data.RestoreProof{}, data.ErrPurgePending
	}
	row, err := tx.HcmPerSecret.Get(ctx, k.ID)
	if err != nil {
		return data.RestoreProof{}, err
	}
	// 复清任务随后独立核验同件同代的回执，未通过则同事务回滚。
	switch row.EraseState {
	case "OPEN":
		return proof, c.f.receipt68(ctx, tx, proof.Seal)
	case "SEALED":
		if c.interrupt {
			return data.RestoreProof{}, data.ErrPurgePending
		}
		return proof, c.f.receipt68(ctx, tx, proof.Receipt)
	case "PURGED":
		return proof, nil
	}
	return data.RestoreProof{}, data.ErrPurgePending
}

// reclean68 由正式复清入口重放原撤用依据，第二阶段故障不能解封或丢账。
func (f *recordsLab67) reclean68(t *testing.T, run *run68, c *copy68) {
	key, water := c.proof.Seal.Key, c.latest
	repo := data.PurgeRepo{Store: f.store, Clock: expire68{}, Guard: f.guard68, Record: data.PurgeVerifyRecord(c), Journal: c}
	job := data.PurgeRecovery{Repo: repo, Latest: c.latest68}
	c.interrupt = true
	if job.Reclean(f.ctx, key) == nil || f.store.DB.HcmPerSecret.GetX(f.ctx, key.ID).EraseState != "SEALED" || !f.hasCipher68(key.ID) {
		t.Fatal("复清回执中断未保持封闭及密文")
	}
	f.read68(t, false)
	run.mark("恢复封闭及回执故障拒读")
	// 重试不得追加原清除回执，普通任务再领取仍应返回同一结果。
	c.interrupt = false
	ensure(t, job.Reclean(f.ctx, key))
	ensure(t, job.Reclean(f.ctx, key))
	f.retry68(t, repo, key, true)
	if c.latest != water || water != 3 {
		t.Fatal("复清重复签发或遗漏库外回执")
	}
}
