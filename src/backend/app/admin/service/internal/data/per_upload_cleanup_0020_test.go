// 外置迟到写、未登记的同前缀孤件和断点必须可反复清理。
package data

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// TestPER0020Sweep 分块收取跨过期，先拒绝就绪，再扫保留前缀。
func TestPER0020Sweep(t *testing.T) {
	r, ctx, now := fixture20(t)
	raw := []byte("synthetic-delayed")
	p := plan20(raw)
	begin20(t, ctx, r, p)
	q := part20(p, 1, raw)
	// 占位后推进时钟，模拟落盘延迟。
	q.Content = &observed20{src: q.Content, check: func() { *now = now.Add(24 * time.Hour) }}
	if _, err := r.Receive(ctx, q); err == nil {
		t.Fatal("迟到写仍就绪")
	}
	if _, err := r.Sweep(ctx, p.Tenant, 0); err != nil {
		t.Fatal(err)
	}
	verifySweep20(t, ctx, r, p)
}

// verifySweep20 核实到期后对账记录及迟到写。
func verifySweep20(t *testing.T, ctx context.Context, r UploadRepo, p UploadPlan) {
	db := r.Store.DB
	if db.HcmPerUpload.Query().OnlyX(ctx).State != "EXPIRED" || db.HcmPerPart.Query().OnlyX(ctx).State != "PURGED" {
		t.Fatal("未封闭到期尝试")
	}
	late20(t, ctx, r, p)
	reopen20(t, ctx, r, p)
}

// reopen20 只有未受理目标可在重新核权后另开时钟。
func reopen20(t *testing.T, ctx context.Context, r UploadRepo, p UploadPlan) {
	p.Command++
	if next := begin20(t, ctx, r, p); next.Root != p.Command || !next.First.Equal(r.clock()) {
		t.Fatal("过期未受理未换根")
	}
}

// late20 对账再次到达的同前缀对象，不碰相邻编号。
func late20(t *testing.T, ctx context.Context, r UploadRepo, p UploadPlan) {
	dir := os.Getenv("PLAT_PER_MATERIAL_DIR")
	other := p
	other.Command *= 10
	keep := other.area().NewKey()
	for _, key := range []string{p.area().NewKey(), keep} {
		if err := os.WriteFile(filepath.Join(dir, key), []byte("synthetic-orphan"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := r.Sweep(ctx, p.Tenant, 0); err != nil {
		t.Fatal(err)
	}
	// 相邻上传不在清理范围内。
	names, err := os.ReadDir(dir)
	if err != nil || len(names) != 1 || names[0].Name() != keep {
		t.Fatal("孤件未清或误清")
	}
}

// TestPER0020Tamper 外置内容篡改、同序复传和异版挂接均不能绕过验读。
func TestPER0020Tamper(t *testing.T) {
	r, ctx, _ := fixture20(t)
	raw := image20(t)
	p := send20(t, ctx, r, raw)
	row := r.Store.DB.HcmPerPart.Query().FirstX(ctx)
	// 模拟受控库中对象丢失或内容损坏。
	file := filepath.Join(os.Getenv("PLAT_PER_MATERIAL_DIR"), row.ObjectKey)
	if err := os.WriteFile(file, []byte("broken"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := r.Attach(ctx, p, adopt20()); err == nil {
		t.Fatal("损坏的对象可合件")
	}
	if r.Store.DB.HcmPerAsset.Query().CountX(ctx) != 0 {
		t.Fatal("篡改后残留正式件")
	}
}
