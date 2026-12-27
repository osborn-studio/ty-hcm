// 选组前先按真实的整行授权筛查本人指引，禁止用未核权的预检泄露返聘。
package service

import (
	"go-wind-admin/app/admin/service/internal/directory"
	"go-wind-admin/app/admin/service/internal/perfile"
	"testing"
)

// rehireRows59 两份合成登记都核实为返聘，资料权独立判定。
func rehireRows59(t *testing.T) ([]perfile.Row, HireIndex) {
	t.Helper()
	rows, err := perfile.HireLayout.CheckSheet(hireSheet(t)[0])
	if err != nil {
		t.Fatal(err)
	}
	x := hireSource(rows)
	checkedHires(x)
	for line, m := range x.Matches {
		m.Decision = "REHIRE"
		x.Matches[line] = m
	}
	return rows, x
}

// TestPER0059WorkbookGuide 同一份原件只有获权行可得到本人核验指引。
func TestPER0059WorkbookGuide(t *testing.T) {
	rows, x := rehireRows59(t)
	// 资料权由当前矩阵裁定，覆盖上传识别时的肯定结论。
	var p HirePreview
	guide := p.workbookGuide(x)
	x.Index.Reviews[3] = directory.ImportReview{}
	guide(rows, x.Index.Reviews)
	notices := p.Notices()
	if len(notices) != 2 || notices[0].State != "REHIRE" || notices[1].State != "FAILED" {
		t.Fatal("未按权核实")
	}
	if len(rows[0].Issues) != 1 || rows[0].Issues[0].Code != "REHIRE" || len(rows[1].Issues) != 0 {
		t.Fatal("错发报告提示")
	}
}
