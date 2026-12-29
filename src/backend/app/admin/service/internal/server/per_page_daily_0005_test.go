// 日名册从真实授权和单据生成页面要用的选项。
package server_test

import (
	"fmt"
	"testing"

	"github.com/stretchr/testify/require"
)

// TestPERPage0005Daily 查询日、筛选编号及名称与同一名册一致，未授权不提供导出列。
func TestPERPage0005Daily(t *testing.T) {
	x := startFormalWith0037(t, formalOptions0037{Extend: dailyCatalog61})
	openFirst60(t, x)
	perDirect(t, x.fixture, x.maker.User.UserID, "handle")
	p := x.reader.call(t, dailyPath61+"list", object{"tab": "ACTIVE"}, 200)
	require.Equal(t, x.day, p["day"])
	require.Empty(t, p["exportFields"])
	row := p["items"].([]any)[0].(object)
	require.Equal(t, []any{"DETAIL"}, row["actions"])
	require.Empty(t, row["caseId"])
	// 每项编号可原样用于查询。
	checkOptions0005(t, p, row)
	perDirect(t, x.fixture, x.maker.User.UserID, "export")
	p = checkDaily61(t, x, "ACTIVE", 1)
	require.Contains(t, p["exportFields"], "staffNo")
	require.Contains(t, p["exportFields"], "phone")
	require.NotContains(t, p["exportFields"], "bank.number")
}

// checkOptions0005 校验五类筛选项及中文。
func checkOptions0005(t *testing.T, p, row object) {
	t.Helper()
	for _, k := range []string{"company", "store", "department", "position", "status"} {
		v := row["fields"].(object)[k]
		name := row["names"].(object)[k]
		require.NotEmpty(t, v, k)
		require.NotEmpty(t, name, k)
		require.Equal(t, object{v.(string): name}, p["filters"].(object)[k].(object)["options"], k)
	}
}

// TestPERPage0005Pending 本页行对应已送审的原单，无正式工号。
func TestPERPage0005Pending(t *testing.T) {
	x := startFormalWith0037(t, formalOptions0037{Extend: dailyCatalog61})
	perDirect(t, x.fixture, x.maker.User.UserID, "handle")
	d := x.register0037(t)
	x.approve0037(t, d)
	p := checkDaily61(t, x, "PENDING", 1)
	row := p["items"].([]any)[0].(object)
	require.Equal(t, fmt.Sprint(d.CaseID), row["caseId"])
	require.Equal(t, []any{"VIEW_ENTRY"}, row["actions"])
	require.Equal(t, "待入职", row["fields"].(object)["status"])
	require.NotContains(t, p["filters"], "department")
	require.NotContains(t, row["fields"], "staffNo")
}
