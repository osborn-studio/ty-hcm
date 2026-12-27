// P15、P24 结构驳回也要能定位，不能执行公式或把错误表头作为原因返回。
package data

import (
	"context"
	"errors"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/perfile"
	"slices"
	"strings"
	"testing"
)

// TestPER0057IssueCell 从真实上传接收文件，在原件校验阶段分别拒绝公式和列名。
func TestPER0057IssueCell(t *testing.T) {
	t.Run("公式", func(t *testing.T) { issueCell57(t, badFormula57(t), []string{"2", "1", "FORMULA"}) })
	t.Run("表头", func(t *testing.T) {
		sheets, err := perfile.ReadWorkbook(corrected58(t))
		if err != nil {
			t.Fatal(err)
		}
		sheets[0].Rows[0][8] = "合成工资值"
		raw, err := perfile.Workbook(sheets)
		if err != nil {
			t.Fatal(err)
		}
		issueCell57(t, raw, []string{"1", "9", "HEADER"})
	})
}

// issueCell57 结构失败必须拒绝业务受理，只允许固定的坐标、代码和改法。
func issueCell57(t *testing.T, raw []byte, want []string) {
	t.Helper()
	r, ctx, _ := fixture20(t)
	p := plan20(raw)
	p.Category, p.Extension = "IMPORT", "xlsx"
	before := orderCounts57(ctx, r.Store.DB)
	begin20(t, ctx, r, p)
	if _, err := r.Receive(ctx, part20(p, 1, raw)); err != nil {
		t.Fatal(err)
	}
	// 从上传仓库取得的错误应携带安全位置，不要求调用者再解析原件。
	err := r.Workbook(ctx, p, func(_ context.Context, tx *ent.Tx, b *ImportSource) error {
		_, e := b.OriginalRows(tx, p, perfile.HireLayout)
		return e
	})
	if err == nil || orderCounts57(ctx, r.Store.DB) != before {
		t.Fatal("非法文件未拒绝")
	}
	checkCell57(t, err, want)
}

// checkCell57 只允许读取静态字典生成的问题清单。
func checkCell57(t *testing.T, err error, want []string) {
	t.Helper()
	var found interface{ Report() []byte }
	if !errors.As(err, &found) {
		t.Fatal("驳回丢失物理位置", err)
	}
	sheets, e := perfile.ReadWorkbook(found.Report())
	if e != nil || len(sheets) != 1 || len(sheets[0].Rows) != 2 {
		t.Fatal("问题清单不可用")
	}
	r := sheets[0].Rows[1]
	if len(r) != 4 || !slices.Equal(r[:3], want) || r[3] == "" || strings.Contains(strings.Join(r, ""), "合成工资值") {
		t.Fatal("列号、原因或改法不正确")
	}
}
