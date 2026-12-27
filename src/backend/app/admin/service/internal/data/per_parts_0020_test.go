// 分块先登记后收字节，临时文件只存验读通过的密文。
package data

import (
	"bytes"
	"context"
	"io"
	"os"
	"path/filepath"
	"testing"

	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/perstore"
)

// observed20 读取第一个字节时验证另一连接已能查到占位。
type observed20 struct {
	check func()    // 首次读取的回查
	src   io.Reader // 仅合成数据
}

// Read 回查成功前不提供内容。
func (v *observed20) Read(b []byte) (int, error) {
	if v.check != nil {
		v.check()
		v.check = nil
	}
	return v.src.Read(b)
}

// part20 按声明的单个序号提交对应的字节。
func part20(p UploadPlan, n int32, raw []byte) UploadPart {
	return UploadPart{Plan: p, Ordinal: n, Digest: sumText(raw), Size: int64(len(raw)), Content: bytes.NewReader(raw)}
}

// TestPER0020Parts 首块声明提交、重复回查、异义和临时密文。
func TestPER0020Parts(t *testing.T) {
	r, ctx, _ := fixture20(t)
	raw := []byte("synthetic-private-fragment")
	p := plan20(raw)
	begin20(t, ctx, r, p)
	q := part20(p, 1, raw)
	// 首次读取时不得仍无记录。
	q.Content = &observed20{src: q.Content, check: func() {
		row := r.Store.DB.HcmPerPart.Query().OnlyX(ctx)
		if row.State != "PENDING" || row.SizeBytes != q.Size || row.Digest != q.Digest {
			t.Fatal("未登记先收块")
		}
	}}
	if n, err := r.Receive(ctx, q); err != nil || n != 1 {
		t.Fatal("接收失败", err)
	}
	verifyPart20(t, ctx, r.Store.DB, raw)
	repeatPart20(t, ctx, r, p)
}

// verifyPart20 物理目录只含专属密文且不得带原始文件名。
func verifyPart20(t *testing.T, ctx context.Context, db *ent.Client, plain []byte) {
	row := db.HcmPerPart.Query().OnlyX(ctx)
	dir := os.Getenv("PLAT_PER_MATERIAL_DIR")
	entries, err := os.ReadDir(dir)
	if err != nil || len(entries) != 1 || entries[0].Name() != row.ObjectKey || row.State != "READY" {
		t.Fatal("临时键未就绪")
	}
	data, err := os.ReadFile(filepath.Join(dir, row.ObjectKey))
	if err != nil || bytes.Contains(data, plain) || len(data) <= len(plain) {
		t.Fatal("明文落盘")
	}
}

// repeatPart20 已就绪同摘要返回进度，异义不能覆盖。
func repeatPart20(t *testing.T, ctx context.Context, r UploadRepo, p UploadPlan) {
	raw := []byte("synthetic-private-fragment")
	if n, err := r.Receive(ctx, part20(p, 1, raw)); err != nil || n != 1 {
		t.Fatal("重试进度错误")
	}
	raw[0] ^= 1
	if _, err := r.Receive(ctx, part20(p, 1, raw)); err == nil {
		t.Fatal("同序异义被接受")
	}
	if r.Store.DB.HcmPerPart.Query().CountX(ctx) != 1 {
		t.Fatal("新增重复记录")
	}
}

// TestPER0020Resume 断点、假摘要和越界序号不得被算入进度。
func TestPER0020Resume(t *testing.T) {
	r, ctx, _ := fixture20(t)
	raw := bytes.Repeat([]byte("x"), perstore.ChunkSize+1)
	p := plan20(raw)
	q := part20(p, 1, raw[:perstore.ChunkSize])
	if _, err := r.Receive(ctx, q); err == nil {
		t.Fatal("无首传受理")
	}
	begin20(t, ctx, r, p)
	resume20(t, ctx, r, q)
}

// resume20 短读不能转就绪，原序号需可续传。
func resume20(t *testing.T, ctx context.Context, r UploadRepo, q UploadPart) {
	raw := []byte("xxxx")
	p := q.Plan
	broken := q
	broken.Content = bytes.NewReader(raw[:4])
	if _, err := r.Receive(ctx, broken); err == nil {
		t.Fatal("短读转就绪")
	}
	if n, err := r.Receive(ctx, q); err != nil || n != 1 {
		t.Fatal("断点续传失败", err)
	}
	// 后续序号不允许在末尾追加字节。
	if _, err := r.Receive(ctx, part20(p, 3, raw[:1])); err == nil {
		t.Fatal("序号越界")
	}
	if n, err := r.Receive(ctx, part20(p, 2, raw[:1])); err != nil || n != 2 {
		t.Fatal("末块错误")
	}
}

// TestPER0020ReadyDeadline 即使授权时未到期，提交就绪前过期也不能发布进度。
func TestPER0020ReadyDeadline(t *testing.T) {
	r, ctx, now := fixture20(t)
	raw := []byte("synthetic-ready")
	p := plan20(raw)
	first := begin20(t, ctx, r, p)
	calls := 0
	r.Guard = func(_ context.Context, tx *ent.Tx, _ UploadPlan) error {
		calls++
		// 模拟第二个事务的上游钩子耗尽余下期限。
		if calls == 2 {
			advance20(tx, func() { *now = first.Deadline })
		}
		return nil
	}
	if _, err := r.Receive(ctx, part20(p, 1, raw)); err == nil || calls != 2 {
		t.Fatal("跨截止仍然发布进度")
	}
	requirePending20(t, ctx, r)
}

// requirePending20 事务回滚后应仍保留原占位。
func requirePending20(t *testing.T, ctx context.Context, r UploadRepo) {
	if r.Store.DB.HcmPerPart.Query().OnlyX(ctx).State != "PENDING" {
		t.Fatal("到期仍就绪")
	}
}

// advance20 在最后的提交阶段模拟时钟推进。
func advance20(tx *ent.Tx, fn func()) {
	tx.OnCommit(func(next ent.Committer) ent.Committer {
		return ent.CommitFunc(func(ctx context.Context, tx *ent.Tx) error {
			fn()
			return next.Commit(ctx, tx)
		})
	})
}

// TestPER0020Parallel 同一分块并发落地也只能有一个已验证对象。
func TestPER0020Parallel(t *testing.T) {
	r, ctx, _ := fixture20(t)
	raw := []byte("synthetic-concurrent")
	p := plan20(raw)
	begin20(t, ctx, r, p)
	results := make(chan bool, 2)
	// 两次传输各自读取独立的流。
	for range 2 {
		go func() {
			n, err := r.Receive(ctx, part20(p, 1, raw))
			results <- err == nil && n == 1
		}()
	}
	first, second := <-results, <-results
	if !first || !second {
		t.Fatal("同序重放未能复用现有进度")
	}
	verifyPart20(t, ctx, r.Store.DB, raw)
}
