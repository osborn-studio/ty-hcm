// 合成跨块附件只落在本例独立目录，正式读链与封闭任务共享企业锁。
package data

import (
	"bytes"
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"go-wind-admin/app/admin/service/internal/cleanup"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/app/admin/service/internal/perstore"
)

// attachment56 归单后从原单工作重算日期，先让首块在有效期内通过。
func attachment56(t *testing.T) *trial56 {
	t.Setenv("PLAT_PER_MATERIAL_DIR", t.TempDir())
	f := overdue55(t)
	f.change55(t, time.Now().UTC().AddDate(0, -1, 0).Truncate(24*time.Hour))
	r := UploadRepo{Store: repo19(t, f.repo.Store.DB, keys19("TEMP", "ASSET", "REPORT"))}
	r.Guard = func(context.Context, *ent.Tx, UploadPlan) error { return nil }
	raw := image20(t)
	asset, err := r.Attach(f.ctx, send20(t, f.ctx, r, raw), adopt20())
	if err != nil {
		t.Fatal(err)
	}
	// 接回锁内实时计期，源件为 0020 归单的独立密文。
	f.repo.Store = r.Store
	f.repo.Store.Uses = RetentionRepo{}.Uses()
	f.q.Ref = asset.Ref
	f.q.Purpose = "DOWNLOAD"
	part, err := f.repo.Store.DownloadChunk(f.ctx, f.q, 0)
	if err != nil || !bytes.Equal(part, raw[:perstore.ChunkSize]) || f.copy56() != nil {
		t.Fatal("合法首块或复制失败", err)
	}
	clear(part)
	return f
}

// copy56 复制方按真实身份和原件核准动作，拒绝时不产生新件。
func (f *trial56) copy56() error {
	q, r := f.q, f.repo.Store
	q.Purpose = "COPY"
	tx, err := r.DB.Tx(f.ctx)
	if err != nil {
		return err
	}
	defer cleanup.Finish(tx.Rollback)
	// 按原资料回查实际业务锁集合。
	target := materialTarget{tenant: q.Ref.Tenant, book: q.Book, user: q.User, binding: q.Binding, secret: q.Ref.ID, use: q.Scope}
	if err = r.lockRequest(f.ctx, tx, target); err != nil {
		return err
	}
	if err = r.GuardCopy(f.ctx, tx, q); err != nil {
		return err
	}
	return tx.Commit()
}

// blocked56 在另一事务持锁时启动两次真实访问。
func (f *trial56) blocked56(t *testing.T, tx *ent.Tx) <-chan bool {
	t.Helper()
	result := make(chan bool, 2)
	go func() {
		part, err := f.repo.Store.DownloadChunk(f.ctx, f.q, perstore.ChunkSize)
		result <- err != nil && len(part) == 0
		clear(part)
	}()
	go func() {
		result <- f.copy56() != nil
	}()
	// 只观测本事务的真实锁等待链。两个访问方均被阻塞后，封闭事务才可继续。
	require.Eventually(t, func() bool { return waiters56(f.ctx, tx) }, 10*time.Second, 10*time.Millisecond, "下载和复制没有同时进入锁等待")
	return result
}

// TestPER0056ConcurrentRead 追溯离职使原件到期，封闭事务与余块和复制争用同一企业锁。
func TestPER0056ConcurrentRead(t *testing.T) {
	f := attachment56(t)
	f.change55(t, time.Date(2025, 8, 30, 0, 0, 0, 0, time.UTC))
	var blocked <-chan bool
	f.repo.Record = func(ctx context.Context, tx *ent.Tx, event PurgeEvent) error {
		if event.Stage != "SEALED" {
			return errSecret
		}
		// 在回执提交之前保持企业锁，复验双方没有提前结束等待。
		blocked = f.blocked56(t, tx)
		if !waiters56(ctx, tx) {
			t.Error("封闭提交前未观察到两个等待锁的访问方")
		}
		return f.record(ctx, tx, event)
	}
	key, err := f.repo.Seal(f.ctx, f.q.Ref)
	if err != nil || blocked == nil || !<-blocked || !<-blocked {
		t.Fatal("封闭后下载或复制仍成功", err)
	}
	// 删除回执故障即使留下完整密文也不能重开。
	f.recovered56(t, key)
}

// reject56 旧链接、普通查阅和单独授权复制均不可得。
func (f *trial56) reject56(t *testing.T) {
	t.Helper()
	q := f.q
	q.Purpose = "DETAIL"
	denied19(t, f.ctx, f.repo.Store, q)
	q.Purpose = "DOWNLOAD"
	part, err := f.repo.Store.DownloadChunk(f.ctx, q, 0)
	if err == nil || len(part) > 0 || f.copy56() == nil {
		t.Fatal("封闭后旧件可用")
	}
}

// recovered56 恢复落库后再次重算，已封闭的旧件只停删，不能重新开放。
func (f *trial56) recovered56(t *testing.T, key per.PurgeKey) {
	started, done := make(chan struct{}), make(chan error, 1)
	f.repo.Record = func(_ context.Context, _ *ent.Tx, event PurgeEvent) error {
		if event.Stage == "PURGED" {
			go func() { done <- f.restoreWork56(started) }()
			<-started
		}
		return errSecret
	}
	f.paused(t, key)
	f.reject56(t)
	if err := <-done; err != nil {
		t.Fatal("恢复结果落库失败", err)
	}
	// 这里即使回执成功也不能删除恢复后仍有保留事由的资料。
	f.repo.Record = f.record
	f.paused(t, key)
	f.reject56(t)
	if f.repo.Store.DB.HcmPerViewLog.Query().CountX(f.ctx) != 1 {
		t.Fatal("不应有首块以外的授权")
	}
}

// restoreWork56 只模拟 0053 已核准的落库结果，持同一企业锁，与删密文的事务互斥。
func (f *trial56) restoreWork56(started chan<- struct{}) error {
	tx, err := f.repo.Store.DB.Tx(f.ctx)
	close(started)
	if err != nil {
		return err
	}
	defer cleanup.Finish(tx.Rollback)
	if err = lockUseJob(f.ctx, tx, 1, f.q.Ref.ID); err != nil {
		return err
	}
	// 按主岗与雇佣一致的区间恢复，不重开任何原件。
	if err = tx.HcmPerEmployment.Update().ClearValidUntil().Exec(f.ctx); err != nil {
		return err
	}
	if err = tx.HcmPerSegment.Update().ClearValidUntil().Exec(f.ctx); err != nil {
		return err
	}
	if err = tx.HcmPerExitCurrent.Update().SetState("CANCELLED").SetClosedAt(time.Now()).Exec(f.ctx); err != nil {
		return err
	}
	return tx.Commit()
}
