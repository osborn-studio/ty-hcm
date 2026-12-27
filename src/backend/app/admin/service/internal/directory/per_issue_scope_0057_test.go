// P15 门店授权不通过应定位门店，登记资料本身正确时不能提示改登记号。
package directory

import (
	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/app/admin/service/internal/perfile"
	"testing"
)

// TestPER0057ScopeCell 真实字段版允许两行，只移除第二行的门店对象。
func TestPER0057ScopeCell(t *testing.T) {
	ctx, db := dirEntFixture(t)
	q, rows, e := intake58(t)
	matrixRow13(db, 1, per.InitialFieldMatrix()).SetCompanyKey("公司").ExecX(ctx)
	v := e.Permits[3]
	v.Request.Objects = []string{"另一门店"}
	e.Permits[3] = v
	// 一行越权不阻断其他授权行的预检。
	p := ImportPreflight{Layout: q.Layout}
	plan, err := p.reviewRows(ctx, db, rows, e)
	if err != nil || len(rows[0].Issues) != 0 || len(rows[1].Issues) != 1 {
		t.Fatal("范围核验结果不符", err)
	}
	result, err := perfile.ReadWorkbook(plan.Report())
	if err != nil || len(result) != 1 || len(result[0].Rows) != 2 {
		t.Fatal("缺少问题清单")
	}
	got := result[0].Rows[1]
	if got[0] != "3" || got[1] != "5" || got[2] != "SCOPE" || got[3] == "" {
		t.Fatal("门店无权仍指向登记号", got)
	}
}
