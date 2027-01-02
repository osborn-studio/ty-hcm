// 需要核实本人和已经办理过的行，页面要写明怎么办，不带出别人的单据。
package server_test

import (
	"testing"

	"github.com/stretchr/testify/require"
)

// TestPER0058GuideWording 同名两人先核实本人；办过的登记改了内容，提示去查原单。
func TestPER0058GuideWording(t *testing.T) {
	x := startFormalWith0037(t, formalOptions0037{Extend: formalIntake57})
	sheet := hireSheet58(publishIntake58(t, x, 2, 0), x)
	same := cloneSheets58(sheet)
	same[0].Rows[2][1] = same[0].Rows[1][1]
	_, out := preview58(t, x, same)
	verify := map[int]string{1: "入职登记号需要先核实本人：核实本人和登记归属后重新检查"}
	require.Equal(t, verify, issues58(t, out, 2))
	require.Equal(t, verify, issues58(t, out, 3))
	// 两人姓名不同，可以直接办理，其中一人办完后再改工资。
	q, p := preview58(t, x, sheet)
	q["keys"] = intakeKeys58(t, p)[:1]
	done := x.reader.call(t, intakePath57+"confirm", q, 200)
	docket := intakeLine58(t, done, intakeKeys58(t, p)[0])["caseId"]
	require.NotEmpty(t, docket)
	sheet[0].Rows[1][8] = "6300.00"
	_, again := preview58(t, x, sheet)
	require.Equal(t, map[int]string{1: "入职登记号已经办理过：请查原单，在原单内核对或修改，不要重复发单"}, issues58(t, again, 2))
	require.Empty(t, issues58(t, again, 3))
}
