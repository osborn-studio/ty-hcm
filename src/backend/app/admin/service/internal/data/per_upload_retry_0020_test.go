// 模拟清理与在途接收交错、删除后回填失败，验证重试不复活失效材料。
package data

import (
	"context"
	"errors"
	"os"
	"testing"
	"time"

	"go-wind-admin/app/admin/service/internal/data/ent"
)

// TestPER0020SweepReceiving 在客户端传输尚未返回时清除已登记的占位。
func TestPER0020SweepReceiving(t *testing.T) {
	r, ctx, now := fixture20(t)
	raw := []byte("synthetic-inflight")
	p := plan20(raw)
	begin20(t, ctx, r, p)
	q := part20(p, 1, raw)
	started, release := make(chan struct{}), make(chan struct{})
	q.Content = &observed20{src: q.Content, check: func() { close(started); <-release }}
	done := make(chan error, 1)
	go func() { _, err := r.Receive(ctx, q); done <- err }()
	// 此时占位已经提交，未持有客户传输期间的数据库锁。
	<-started
	*now = now.Add(25 * time.Hour)
	_, err := r.Sweep(ctx, p.Tenant, 0)
	close(release)
	if receive := <-done; err != nil || receive == nil {
		t.Fatal("在途接收越过清理")
	}
	emptyArea20(t, ctx, r, "PURGED")
}

// emptyArea20 真实外部文件已经不存在，数据库保持预期的关闭状态。
func emptyArea20(t *testing.T, ctx context.Context, r UploadRepo, state string) {
	t.Helper()
	entries, err := os.ReadDir(os.Getenv("PLAT_PER_MATERIAL_DIR"))
	if err != nil || len(entries) != 0 || r.Store.DB.HcmPerPart.Query().OnlyX(ctx).State != state {
		t.Fatal("分块清理状态或物理对象不符", state)
	}
}

// TestPER0020SweepAfterRemoval 外删已成但更新回执失败后，重查空目录并只登记一次。
func TestPER0020SweepAfterRemoval(t *testing.T) {
	r, ctx, now := fixture20(t)
	send20(t, ctx, r, []byte("synthetic-retry"))
	*now = now.Add(25 * time.Hour)
	failReceipt20(r.Store.DB)
	if _, err := r.Sweep(ctx, 1, 0); err == nil {
		t.Fatal("回填失败却确认清除")
	}
	emptyArea20(t, ctx, r, "CLOSED")
	retrySweep20(t, ctx, r)
}

// retrySweep20 核对重复投递对账的最终版号。
func retrySweep20(t *testing.T, ctx context.Context, r UploadRepo) {
	version := r.Store.DB.HcmPerPart.Query().OnlyX(ctx).Version
	// 重试必须能恢复，重复确认不应再次升版。
	for range 2 {
		if _, err := r.Sweep(ctx, 1, 0); err != nil {
			t.Fatal("未能重试清除")
		}
		emptyArea20(t, ctx, r, "PURGED")
		if r.Store.DB.HcmPerPart.Query().OnlyX(ctx).Version != version+1 {
			t.Fatal("重复登记清除")
		}
	}
}

// failReceipt20 只让第一次回填失败，前置封闭正常提交。
func failReceipt20(db *ent.Client) {
	failed := false
	db.HcmPerPart.Use(func(next ent.Mutator) ent.Mutator {
		return ent.MutateFunc(func(ctx context.Context, m ent.Mutation) (ent.Value, error) {
			if state, ok := m.Field("state"); ok && state == "PURGED" && !failed {
				failed = true
				return nil, errors.New("synthetic-update")
			}
			return next.Mutate(ctx, m)
		})
	})
}
