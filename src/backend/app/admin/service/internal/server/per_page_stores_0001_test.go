// 跨店草稿的原店、接收店和两边都有权限的经办分别查看同一张申请。
package server_test

import (
	"github.com/stretchr/testify/require"
	"go-wind-admin/app/admin/service/internal/per"
	"testing"
)

// TestPERPage0001Stores 接收侧不能读取原店名称或使用原店资料权限。
func TestPERPage0001Stores(t *testing.T) {
	a := reservationSetup44(t)
	a.grant7(t, a.checker, "transfer", "b")
	a.grant7(t, a.officer, "transfer", "a")
	a.advance7(t, 1)
	a.reservationDrafts44(t)
	q := object{"moveType": "调店或调岗"}
	both := pageList1(t, a.reader, "moves", q)
	require.NotEmpty(t, both["otherStoreName"])
	home := pageList1(t, a.officer, "moves", q)
	require.NotContains(t, home, "otherStoreName")
	require.NotContains(t, home["actions"], "SUBMIT")
	// 接收门店单独禁止工号，不得从原店推断或借用。
	m := matrixRecord12{4002, "INDEPENDENT", per.InitialFieldMatrix()}
	m.fields["handle"]["staffNo"] = "none"
	m.save(t, a.approvalEnv)
	checkReceiving1(t, a.checker, q, both)
}

// checkReceiving1 两侧的件数和条件不能暴露无权门店。
func checkReceiving1(t *testing.T, f *fixture, q, both object) {
	t.Helper()
	const path = "enterprise-personnel/moves/list"
	dest := f.call(t, path, q, 200)
	require.Equal(t, "1", dest["total"])
	row := dest["items"].([]any)[0].(object)
	require.Equal(t, both["caseId"], row["caseId"])
	require.Equal(t, both["otherStoreName"], row["otherStoreName"])
	require.NotContains(t, row, "storeName")
	require.NotContains(t, row, "positionName")
	require.NotContains(t, row, "staffNo")
	// 未获权的工号不能通过筛选反查。
	q["keyword"] = both["staffNo"]
	require.Equal(t, "0", f.call(t, path, q, 200)["total"])
	delete(q, "keyword")
	q["storeId"] = "4001"
	require.Equal(t, "0", f.call(t, path, q, 200)["total"])
}

// TestPERPage0001NoTarget 正式单据不应再含待发起稿的编辑定位。
func TestPERPage0001NoTarget(t *testing.T) {
	x := startFormal0037(t)
	x.register0037(t)
	row := pageList1(t, x.reader, "entries", object{"tab": "等员工"})
	require.NotContains(t, row, "draftTarget")
	require.NotContains(t, row["actions"], "DELETE")
}
