// 合成工作簿逐人拆分，错误清单不续原批时钟。
package data

import (
	"context"
	"testing"
	"time"

	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/perfile"
)

// book20 生成带前导零和两位合成人员的工作簿。
func book20(t *testing.T, ctx context.Context, r UploadRepo, multi bool) UploadPlan {
	sheets := []perfile.Sheet{{Name: "人员", Rows: [][]string{{"人员号", "姓名"}, {"0007", "合成人甲"}, {"0008", "合成人乙"}}}}
	if multi {
		sheets = append(sheets, perfile.Sheet{Name: "任职", Rows: [][]string{{"其他"}}})
	}
	body, err := perfile.Workbook(sheets)
	if err != nil {
		t.Fatal(err)
	}
	// 新上传沿用原批而不从预检开始计时。
	p := plan20(body)
	p.Category, p.Extension = "IMPORT", "xlsx"
	begin20(t, ctx, r, p)
	if _, err = r.Receive(ctx, part20(p, 1, body)); err != nil {
		t.Fatal(err)
	}
	return p
}

// TestPER0020Workbook 保留原批绝对期限，单独转正式的资料不能带上他人。
func TestPER0020Workbook(t *testing.T) {
	r, ctx, now := fixture20(t)
	p := book20(t, ctx, r, false)
	end := now.Add(24 * time.Hour)
	*now = now.Add(23 * time.Hour)
	if err := r.Workbook(ctx, p, copy20); err != nil {
		t.Fatal(err)
	}
	db := r.Store.DB
	checkSplit20(t, ctx, r, end)
	// 到期不得继续拿原件建副本，已办行只回查。
	*now = end
	if err := r.Workbook(ctx, p, copy20); err == nil || db.HcmPerSecret.Query().CountX(ctx) != 2 {
		t.Fatal("原批续期")
	}
}

// copy20 模拟后续预检已锁定一个获准人员，另一个只进报告。
func copy20(ctx context.Context, tx *ent.Tx, b *ImportSource) error {
	a := adopt20()
	a.Use.Due = nil
	if _, err := b.Adopt(ctx, []int{2}, a); err != nil {
		return err
	}
	rows := []perfile.Row{{Tab: "人员", Line: 3, Issues: []perfile.Issue{{Column: 1, Code: "TEXT_ID"}}}}
	_, err := b.Report(ctx, a.Use, rows)
	return err
}

// checkSplit20 解开两份实际密文核对内容及清除时间。
func checkSplit20(t *testing.T, ctx context.Context, r UploadRepo, end time.Time) {
	refs := r.Store.DB.HcmPerSecret.Query().AllX(ctx)
	uses := r.Store.DB.HcmPerRetention.Query().AllX(ctx)
	if len(refs) != 2 || len(uses) != 2 {
		t.Fatal("正式副本或报告缺失")
	}
	// 对比各份独立工作簿的实际数据行。
	for _, row := range refs {
		plain, err := r.Store.Keys.verify(row)
		if err != nil {
			t.Fatal(err)
		}
		sheets, err := perfile.ReadWorkbook(plain)
		if err != nil || len(sheets) != 1 || len(sheets[0].Rows) != 2 {
			t.Fatal("混入他人或副本格式错误")
		}
		verifySheet20(t, row, sheets[0], uses)
	}
	checkDeadlines20(t, uses, end)
}

// checkDeadlines20 留存原时钟。
func checkDeadlines20(t *testing.T, uses []*ent.HcmPerRetention, end time.Time) {
	for _, u := range uses {
		if u.DueAt != nil && !u.DueAt.Equal(end) {
			t.Fatal("时钟不符")
		}
	}
}

// verifySheet20 错误报告只含定位，取用期限必须存在。
func verifySheet20(t *testing.T, row *ent.HcmPerSecret, sheet perfile.Sheet, uses []*ent.HcmPerRetention) {
	if row.Item == "REPORT" {
		if sheet.Rows[1][1] != "3" || sheet.Rows[1][3] != "TEXT_ID" {
			t.Fatal("报告错误")
		}
		for _, u := range uses {
			if u.SecretID == row.ID && u.DueAt == nil {
				t.Fatal("错误报告无期限")
			}
		}
	} else if row.Item != "ASSET" || sheet.Rows[1][0] != "0007" || sheet.Rows[1][1] != "合成人甲" {
		t.Fatal("拆分内容错误")
	}
}

// TestPER0020MultipleSheets 多表在进入预检之前被拒绝。
func TestPER0020MultipleSheets(t *testing.T) {
	r, ctx, _ := fixture20(t)
	p := book20(t, ctx, r, true)
	if err := r.Workbook(ctx, p, copy20); err == nil || r.Store.DB.HcmPerSecret.Query().CountX(ctx) != 0 {
		t.Fatal("多表已受理")
	}
}
