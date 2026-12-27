// 分块、合件、转存及逾期封闭均使用合成材料和独立库。
package data

import (
	"context"
	"testing"
	"time"

	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/per"
)

// fixture20 为每个测试隔离临时目录，按伪时钟控制提交边界。
func fixture20(t *testing.T) (UploadRepo, context.Context, *time.Time) {
	t.Setenv("PLAT_PER_MATERIAL_DIR", t.TempDir())
	db, ctx := db19(t)
	now := time.Now().UTC().Truncate(time.Microsecond)
	repo := UploadRepo{Store: repo19(t, db, keys19("TEMP", "ASSET", "REPORT")), now: func() time.Time { return now }}
	// 这里只模拟第二批在同事务核权和锁定目标。
	repo.Guard = func(context.Context, *ent.Tx, UploadPlan) error { return nil }
	return repo, ctx, &now
}

// plan20 业务目标不接受浏览器文件名。
func plan20(raw []byte) UploadPlan {
	return UploadPlan{Tenant: 1, Book: 2, Member: 3, Binding: 4, Actor: "synthetic", Command: 5,
		Target: "case-slot", Category: "ID_FRONT", Sequence: 1, Edition: 1,
		Extension: "png", Size: int64(len(raw)), Digest: sumText(raw)}
}

// begin20 登记时没有上传任何文件内容。
func begin20(t *testing.T, ctx context.Context, r UploadRepo, p UploadPlan) UploadTicket {
	t.Helper()
	v, err := r.Begin(ctx, p)
	if err != nil {
		t.Fatal(err)
	}
	return v
}

// TestPER0020First 首次、重放、换摘要改错都不重计期限，重启从库里读。
func TestPER0020First(t *testing.T) {
	r, ctx, now := fixture20(t)
	p := plan20([]byte("first"))
	one := begin20(t, ctx, r, p)
	// 首块尚未到达，不得建批或原件。
	if !one.First.Equal(*now) || !one.Deadline.Equal(now.Add(24*time.Hour)) || r.Store.DB.HcmPerAsset.Query().CountX(ctx) != 0 {
		t.Fatal("起算点错误")
	}
	*now = now.Add(23 * time.Hour)
	if got := begin20(t, ctx, r, p); got.ID != one.ID || !got.Deadline.Equal(one.Deadline) {
		t.Fatal("续传延寿")
	}
	correct20(t, ctx, r, one)
}

// correct20 原命令不能变更摘要，改错另起尝试但保留首传时钟。
func correct20(t *testing.T, ctx context.Context, r UploadRepo, one UploadTicket) {
	p := plan20([]byte("fixed"))
	if _, err := r.Begin(ctx, p); err == nil {
		t.Fatal("同命令换摘要")
	}
	p.Command++
	fixed := begin20(t, ctx, r, p)
	if fixed.Root != one.ID || fixed.Attempt != 2 || !fixed.Deadline.Equal(one.Deadline) {
		t.Fatal("改错延寿")
	}
}

// TestPER0020Limits 未授权、超限和不支持的上传不得登记。
func TestPER0020Limits(t *testing.T) {
	r, ctx, _ := fixture20(t)
	p := plan20([]byte("synthetic"))
	bad := []UploadPlan{p, p, p, p}
	bad[0].Size = per.MaterialLimit + 1
	bad[1].Extension = "csv"
	bad[2].Digest = "other"
	bad[3].Size = 0
	// 各错误不得残留任何尝试。
	for _, v := range bad {
		if _, err := r.Begin(ctx, v); err == nil {
			t.Fatal("非法声明被接受")
		}
	}
	r.Guard = nil
	if _, err := r.Begin(ctx, p); err == nil || r.Store.DB.HcmPerUpload.Query().CountX(ctx) != 0 {
		t.Fatal("未核权即登记")
	}
}
