// 只还原隔离模式中的合成密文与旧用途，快照外的事件保存在独立测试内存中。
package data

import (
	"context"
	"testing"
	"time"

	"go-wind-admin/app/admin/service/internal/cleanup"
	"go-wind-admin/app/admin/service/internal/data/ent"
	u "go-wind-admin/app/admin/service/internal/data/ent/hcmperretention"
	"go-wind-admin/app/admin/service/internal/per"
)

// restored56 保存实际提交的封闭和清除依据，再还原较早的库内快照。
func (f *trial56) restored56(t *testing.T) (*ent.HcmPerSecret, *RestoreProof) {
	old := f.row()
	use := f.repo.Store.DB.HcmPerRetention.Query().Where(u.SecretID(old.ID)).OnlyX(f.ctx)
	copy := &RestoreProof{Through: 43}
	f.repo.Record = func(ctx context.Context, tx *ent.Tx, e PurgeEvent) error {
		if err := f.record(ctx, tx, e); err != nil {
			return err
		}
		return copy.record56(ctx, tx, e)
	}
	// 两次真实提交成功后才将事件副本用于还原。
	order, err := f.repo.Prepare(f.ctx, f.seal(t))
	if err != nil || order.Action != per.PurgeDone || f.hasCipher() {
		t.Fatal("缺少原清除回执")
	}
	f.repo.Record = f.record
	f.snapshot56(t, old, use)
	return old, copy
}

// snapshot56 密文、代次和原用途同事务回到备份时刻，不伪造清除状态。
func (f *trial56) snapshot56(t *testing.T, old *ent.HcmPerSecret, use *ent.HcmPerRetention) {
	tx, err := f.repo.Store.DB.Tx(f.ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer cleanup.Finish(tx.Rollback)
	tx.HcmPerSecret.UpdateOneID(old.ID).SetCipher(*old.Cipher).SetVersion(old.Version).SetEraseEpoch(0).SetEraseState("OPEN").ClearPurgedAt().ExecX(f.ctx)
	tx.HcmPerRetention.UpdateOneID(use.ID).SetVersion(use.Version).SetState("OPEN").ClearClosedAt().ExecX(f.ctx)
	if tx.Commit() != nil || !f.hasCipher() {
		t.Fatal("未能还原早期快照")
	}
}

// recovery56 由快照外核对方逐次提供当前独立证明，最新进度来自外部而非证明自报。
func (f *trial56) recovery56(proof *RestoreProof, latest int64) PurgeRecovery {
	return PurgeRecovery{Repo: f.repo, Latest: func(_ context.Context, _ *ent.Tx, k per.PurgeKey) (RestoreProof, error) {
		if k != proof.Seal.Key || latest != proof.Through {
			return RestoreProof{}, errSecret
		}
		return *proof, nil
	}}
}

// TestPER0056Restore 先补撤权，遇到旧业务事实停删，补齐事实后重试只清一次。
func TestPER0056Restore(t *testing.T) {
	f := overdue55(t)
	original, proof := f.restored56(t)
	job, key := f.recovery56(proof, proof.Through), proof.Seal.Key
	f.change55(t, time.Now().UTC().AddDate(0, -1, 0).Truncate(24*time.Hour))
	if job.Reclean(f.ctx, key) == nil || !f.hasCipher() || f.row().EraseState != "SEALED" {
		t.Fatal("未先补封闭或未复核最新阻碍")
	}
	f.reject56(t)
	// 隔离中补回已核实的追溯结果。
	f.change55(t, time.Date(2025, 8, 30, 0, 0, 0, 0, time.UTC))
	if err := job.Reclean(f.ctx, key); err != nil {
		t.Fatal("复清失败", err)
	}
	if err := job.Reclean(f.ctx, key); err != nil {
		t.Fatal("重复复清失败", err)
	}
	f.checkInline(t, original, proof.Seal.Version)
	f.kept56(t)
	f.reject56(t)
}

// kept56 姓名、工号、雇佣和任职历史不属于证卡清除范围。
func (f *trial56) kept56(t *testing.T) {
	db, ctx := f.repo.Store.DB, f.ctx
	who := db.HcmPerPerson.GetX(ctx, 11)
	job := db.HcmPerEmployment.GetX(ctx, 31)
	seg := db.HcmPerSegment.Query().OnlyX(ctx)
	if who.DisplayName != "合成甲" || who.PersonNo != "0007" || job.PersonID != who.ID || seg.EmploymentID != job.ID || job.ValidUntil == nil || seg.ValidUntil == nil || !job.ValidUntil.Equal(*seg.ValidUntil) {
		t.Fatal("复清影响人员或任职历史")
	}
}

// TestPER0056RestoreGap 错版、漏撤权、水位缺口及非隔离库均不放行，完成后复核原件链接。
func TestPER0056RestoreGap(t *testing.T) {
	f := attachment56(t)
	f.change55(t, time.Date(2025, 8, 30, 0, 0, 0, 0, time.UTC))
	_, proof := f.restored56(t)
	complete := *proof
	job, key := f.recovery56(proof, proof.Through), proof.Seal.Key
	// 外部最新进度与证明不一致时不许复清。
	proof.Through--
	f.isolated56(t, job, key)
	*proof = complete
	// 恢复完整水位仍需逐项核销原用途和版号。
	proof.Seal.Revoked = nil
	f.isolated56(t, job, key)
	*proof = complete
	proof.Receipt.Version++
	f.isolated56(t, job, key)
	*proof = complete
	f.finishRecovery56(t, job, key)
}

// isolated56 任何不完整依据均不能允许擦除已还原的载体。
func (f *trial56) isolated56(t *testing.T, job PurgeRecovery, key per.PurgeKey) {
	t.Helper()
	if job.Reclean(f.ctx, key) == nil || !f.hasCipher() || f.row().EraseState != "OPEN" {
		t.Fatal("不完整的清单被采用")
	}
}

// finishRecovery56 旧快照的定位不可解析，原查阅、复制和下载资格都已消失。
func (f *trial56) finishRecovery56(t *testing.T, job PurgeRecovery, key per.PurgeKey) {
	if err := job.Reclean(f.ctx, key); err != nil || f.hasCipher() {
		t.Fatal("未复清旧附件", err)
	}
	f.reject56(t)
	// 核对只包含不可变定位的旧链接。
	tx, err := f.repo.Store.DB.Tx(f.ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer cleanup.Finish(tx.Rollback)
	if err = lockUseJob(f.ctx, tx, key.Tenant, key.ID); err != nil {
		t.Fatal(err)
	}
	if _, err = f.q.Ref.Freeze().Resolve(f.ctx, tx); err == nil {
		t.Fatal("还原后旧链接仍可解析")
	}
}

// record56 只捕获原有清单所需的两种成功事件，其他阶段立即报错。
func (p *RestoreProof) record56(_ context.Context, _ *ent.Tx, event PurgeEvent) error {
	switch event.Stage {
	case "SEALED":
		p.Seal = event
	case "PURGED":
		p.Receipt = event
	default:
		return errSecret
	}
	return nil
}
