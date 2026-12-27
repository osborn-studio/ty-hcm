// 真实验签原批与新版问题报告共用首次接收时钟。
package data

import (
	"context"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/perfile"
	"testing"
	"time"
)

// source57 按正式新人列序上传一份带前零、缺必填项的模板。
func source57(t *testing.T, ctx context.Context, r UploadRepo) UploadPlan {
	t.Helper()
	raw, err := perfile.HireLayout.Template([]string{"0001", "0002"})
	if err != nil {
		t.Fatal(err)
	}
	p := plan20(raw)
	p.Category, p.Extension = "IMPORT", "xlsx"
	begin20(t, ctx, r, p)
	if _, err = r.Receive(ctx, part20(p, 1, raw)); err != nil {
		t.Fatal(err)
	}
	return p
}

// TestPER0057SourceReport 预检未有人员、原单，不得为报告伪造两种归属。
func TestPER0057SourceReport(t *testing.T) {
	r, ctx, now := fixture20(t)
	p := source57(t, ctx, r)
	due := now.Add(24 * time.Hour)
	// 在首传后二十三小时预检，清单只剩一小时有效期。
	*now = now.Add(23 * time.Hour)
	err := r.Workbook(ctx, p, func(ctx context.Context, tx *ent.Tx, b *ImportSource) error {
		rows, e := b.OriginalRows(tx, p, perfile.HireLayout)
		if e != nil || len(rows) != 2 || rows[0].Values["入职登记号"] != "0001" || len(rows[0].Issues) == 0 {
			t.Fatal("原件行", e)
		}
		_, e = b.SaveIssues(ctx, "company", rows)
		return e
	})
	if err != nil {
		t.Fatal(err)
	}
	checkIssues57(t, r, ctx, due)
}

// checkIssues57 解开真实问题清单，检查范围、列数及原截止。
func checkIssues57(t *testing.T, r UploadRepo, ctx context.Context, due time.Time) {
	v := r.Store.DB.HcmPerRetention.Query().OnlyX(ctx)
	s := r.Store.DB.HcmPerSecret.Query().OnlyX(ctx)
	if v.DueAt == nil || !v.DueAt.Equal(due) || v.CaseID != nil || s.PersonID != nil || s.CaseID != nil || s.Item != "REPORT" || v.SubjectKey == nil || *v.SubjectKey != "synthetic" {
		t.Fatal("错归属或续期")
	}
	raw, err := r.Store.Keys.verify(s)
	if err != nil {
		t.Fatal(err)
	}
	defer clear(raw)
	sheets, err := perfile.ReadWorkbook(raw)
	if err != nil || len(sheets) != 1 || sheets[0].Name != "问题清单" || len(sheets[0].Rows) < 2 || len(sheets[0].Rows[0]) != 4 {
		t.Fatal("报告格式", err)
	}
}

// rejectSource57 在有效的回调内分别更换版次、事务和模板用途。
func (b *ImportSource) rejectSource57(t *testing.T, tx *ent.Tx, p UploadPlan) {
	t.Helper()
	other := p
	other.Edition++
	if _, e := b.OriginalRows(tx, other, perfile.HireLayout); e == nil {
		t.Fatal("串模板")
	}
	if _, e := b.OriginalRows(nil, p, perfile.HireLayout); e == nil {
		t.Fatal("未持锁")
	}
	if _, e := b.OriginalRows(tx, p, perfile.OpeningLayout); e == nil {
		t.Fatal("串用途")
	}
}

// TestPER0057SourceGuard 拒绝错事务、换版及旧回调续用。
func TestPER0057SourceGuard(t *testing.T) {
	r, ctx, _ := fixture20(t)
	p := source57(t, ctx, r)
	var old *ImportSource
	err := r.Workbook(ctx, p, func(_ context.Context, tx *ent.Tx, b *ImportSource) error {
		old = b
		b.rejectSource57(t, tx, p)
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err = old.SaveIssues(ctx, "company", nil); err == nil {
		t.Fatal("跨事务使用")
	}
}
