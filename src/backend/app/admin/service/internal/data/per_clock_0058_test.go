// P110 在两个真实上传尝试之间改错，失败和部分受理均从同一首传时刻清理。
package data

import (
	"context"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/perfile"
	"go-wind-admin/pkg/entgo/viewer"
	"os"
	"testing"
	"time"
)

// TestPER0058CleanupClock 到期时核查原件磁盘、分块记录和逐人正式密文。
func TestPER0058CleanupClock(t *testing.T) {
	for _, partial := range []bool{false, true} {
		t.Run(map[bool]string{false: "失败", true: "部分受理"}[partial], func(t *testing.T) {
			r, ctx, now := fixture20(t)
			p := source57(t, ctx, r)
			deadline := now.Add(24 * time.Hour)
			*now = now.Add(23 * time.Hour)
			if err := r.Workbook(ctx, p, preflight58); err != nil {
				t.Fatal(err)
			}
			next := retry58(t, r, p, deadline)
			// 改错重传和原命令重放都不延长首传时钟。
			if partial {
				accept58(t, r, next)
			}
			*now = deadline
			if _, err := r.Sweep(ctx, p.Tenant, 0); err != nil {
				t.Fatal(err)
			}
			cleared58(t, r, partial, deadline)
		})
	}
}

// preflight58 缺资料时只登记问题清单，不能提前生成正式件。
func preflight58(ctx context.Context, tx *ent.Tx, b *ImportSource) error {
	rows, err := b.OriginalRows(tx, b.plan, perfile.HireLayout)
	if err != nil {
		return err
	}
	_, err = b.SaveIssues(ctx, "company", rows)
	return err
}

// corrected58 构造仍有一人不合格的改错副本。
func corrected58(t *testing.T) []byte {
	t.Helper()
	raw, err := perfile.HireLayout.Template([]string{"0001", "0002"})
	if err != nil {
		t.Fatal(err)
	}
	sheets, err := perfile.ReadWorkbook(raw)
	if err != nil {
		t.Fatal(err)
	}
	// 只修正第一行，让另一行保留未受理状态。
	copy(sheets[0].Rows[1][1:], []string{"合成,甲", "", "甲公司", "甲店", "店员", "全职", "月薪", "0.01", "2028-02-29", "", "是", "是", ""})
	body, err := perfile.Workbook(sheets)
	if err != nil {
		t.Fatal(err)
	}
	return body
}

// retry58 只改第一人的安排，第二人仍不合格。
func retry58(t *testing.T, r UploadRepo, p UploadPlan, end time.Time) UploadPlan {
	t.Helper()
	ctx := viewer.NewSystemViewerContext(t.Context())
	body := corrected58(t)
	// 真实签收两次相同分块，原件只留一份。
	p.Command++
	p.Size, p.Digest = int64(len(body)), sumText(body)
	replay58(t, r, p, body)
	if !begin20(t, ctx, r, p).Deadline.Equal(end) {
		t.Fatal("改错延寿")
	}
	return p
}

// replay58 重放必须沿用首批，不能产生第三次尝试。
func replay58(t *testing.T, r UploadRepo, p UploadPlan, body []byte) {
	t.Helper()
	ctx := viewer.NewSystemViewerContext(t.Context())
	for range 2 {
		if v := begin20(t, ctx, r, p); v.Attempt != 2 || v.Root != p.Command-1 {
			t.Fatal("原批不一致")
		}
		if _, err := r.Receive(ctx, part20(p, 1, body)); err != nil {
			t.Fatal(err)
		}
	}
}

// accept58 只把合格人的实际原件行另存为正式副本。
func accept58(t *testing.T, r UploadRepo, p UploadPlan) {
	t.Helper()
	err := r.Workbook(viewer.NewSystemViewerContext(t.Context()), p, func(c context.Context, tx *ent.Tx, b *ImportSource) error {
		rows, e := b.OriginalRows(tx, p, perfile.HireLayout)
		if e != nil || len(rows) != 2 || len(rows[0].Issues) != 0 || len(rows[1].Issues) == 0 {
			t.Fatal("未按行分流", e)
		}
		a := adopt20()
		a.Use.Command, a.Use.Due = p.Command, nil
		_, e = b.Adopt(c, []int{2}, a)
		return e
	})
	if err != nil {
		t.Fatal(err)
	}
}

// cleared58 确认两份原批的未归属行字节已删除，正式件和限时报告各自计期。
func cleared58(t *testing.T, r UploadRepo, partial bool, end time.Time) {
	t.Helper()
	ctx := viewer.NewSystemViewerContext(t.Context())
	db := r.Store.DB
	parts := db.HcmPerPart.Query().AllX(ctx)
	files, err := os.ReadDir(os.Getenv("PLAT_PER_MATERIAL_DIR"))
	if err != nil || len(files) != 0 || len(parts) != 2 {
		t.Fatal("原批清理不完整", err, len(files), len(parts))
	}
	for _, part := range parts {
		if part.State != "PURGED" {
			t.Fatal("分块仍可使用")
		}
	}
	kept58(t, r, partial, end)
}

// kept58 原件到期不误删个人正式副本。
func kept58(t *testing.T, r UploadRepo, partial bool, end time.Time) {
	t.Helper()
	ctx := viewer.NewSystemViewerContext(t.Context())
	db := r.Store.DB
	refs := db.HcmPerSecret.Query().AllX(ctx)
	if len(refs) != map[bool]int{false: 1, true: 2}[partial] {
		t.Fatal("正式副本数量异常")
	}
	// 问题报告不得计为正式副本。
	assets := 0
	for _, s := range refs {
		if s.Item == "ASSET" {
			assets++
			personal58(t, r, s)
		}
	}
	if assets != map[bool]int{false: 0, true: 1}[partial] {
		t.Fatal("已受理副本数不符")
	}
	checkDeadlines20(t, db.HcmPerRetention.Query().AllX(ctx), end)
}

// personal58 正式原件保留前零及带逗号姓名，不得夹入未受理行。
func personal58(t *testing.T, r UploadRepo, s *ent.HcmPerSecret) {
	t.Helper()
	raw, err := r.Store.Keys.verify(s)
	if err != nil {
		t.Fatal(err)
	}
	defer clear(raw)
	rows, err := perfile.HireLayout.Check(raw)
	if err != nil || len(rows) != 1 || rows[0].Values["入职登记号"] != "0001" || rows[0].Values["姓名"] != "合成,甲" {
		t.Fatal("混入其他人", err)
	}
}
