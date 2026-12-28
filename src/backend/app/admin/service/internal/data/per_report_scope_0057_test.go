// 旧报告和新版问题清单均只能在原导入事务中生成，不能拿普通附件申请报告。
package data

import (
	"context"
	"testing"

	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/perfile"
)

// TestPER0057ReportScope 真实导入件的用途不得被副本替换。同一预检反复生成只保留一份。
func TestPER0057ReportScope(t *testing.T) {
	r, ctx, _ := fixture20(t)
	p := source57(t, ctx, r)
	err := r.Workbook(ctx, p, func(c context.Context, tx *ent.Tx, b *ImportSource) error {
		rows, err := b.OriginalRows(tx, p, perfile.HireLayout)
		if err != nil {
			return err
		}
		return checkReportScope57(t, c, b, rows)
	})
	if err != nil {
		t.Fatal(err)
	}
}

// checkReportScope57 同一次验签中，复制的错误意图和原始报告请求都以实际上传为准。
func checkReportScope57(t *testing.T, c context.Context, b *ImportSource, rows []perfile.Row) error {
	t.Helper()
	changed := *b
	changed.plan.Category = "ID_FRONT"
	if _, bad := changed.SaveIssues(c, "company", rows); bad == nil {
		t.Error("非导入用途生成报告")
	}
	// 不接受错用后的新对象，也不允许原件重试产生两份密文。
	first, err := b.SaveIssues(c, "company", rows)
	if err != nil {
		return err
	}
	again, err := b.SaveIssues(c, "company", rows)
	if first.ID <= 0 || again.ID != first.ID {
		t.Error("重复登记清单")
	}
	return err
}
