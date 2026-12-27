// 范围和列权是不同失败，缺工资核权时应给出正确位置，不在报告写回工资值。
package directory

import (
	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/app/admin/service/internal/perfile"
	"testing"
)

// TestPER0057FieldCell 同门店同模板只撤第二行工资权，报告应指工资列且不包含值。
func TestPER0057FieldCell(t *testing.T) {
	ctx, db := dirEntFixture(t)
	q, rows, e := intake58(t)
	matrixRow13(db, 1, per.InitialFieldMatrix()).SetCompanyKey("公司").ExecX(ctx)
	delete(e.Permits[3].Grants[0].Fields, "salary")
	plan, err := (ImportPreflight{Layout: q.Layout}).reviewRows(ctx, db, rows, e)
	if err != nil {
		t.Fatal(err)
	}
	sheets, err := perfile.ReadWorkbook(plan.Report())
	if err != nil || len(sheets) != 1 || len(sheets[0].Rows) != 2 {
		t.Fatal("报告错误", err)
	}
	// 第 9 列为工资金额，只显示固定位置、原因、改法。
	r := sheets[0].Rows[1]
	if len(r) != 4 || r[0] != "3" || r[1] != "9" || r[2] != "SCOPE" || r[3] != "核对获准范围与资料归属" {
		t.Fatal("工资列权限定位错误", r)
	}
}
