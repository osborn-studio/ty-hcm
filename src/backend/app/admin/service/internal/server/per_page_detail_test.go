// 员工详情按授权显示岗位、历史、金额与备注。
package server_test

import (
	"github.com/stretchr/testify/require"
	"testing"
)

// detailCatalog3 只增开测试所需的只读列。
func detailCatalog3(rows []object) []object {
	rows = dailyCatalog61(rows)
	for _, row := range rows {
		if row["action"] != "handle" {
			continue
		}
		fields := row["profile"].(object)["fields"].(object)
		for _, k := range []string{"salary", "history.position", "note", "identity.photo", "bank.photo"} {
			fields[k] = []string{"read"}
		}
	}
	return rows
}

// TestPERPage0003Detail 展示当日岗位和阶段，金额先遮住再查看，不回传照片地址。
func TestPERPage0003Detail(t *testing.T) {
	x := startFormalWith0037(t, formalOptions0037{Extend: detailCatalog3})
	q, row, item := x.pageOpened3(t)
	require.NotContains(t, row, "posts")
	require.Len(t, item["posts"], 1)
	post := item["posts"].([]any)[0].(object)
	require.Equal(t, "PRIMARY", post["kind"])
	require.Equal(t, row["names"].(object)["position"], post["names"].(object)["position"])
	require.NotEmpty(t, post["from"])
	require.NotEmpty(t, item["events"])
	require.Equal(t, "0", item["noteVersion"])
	require.NotEmpty(t, item["salaryUnit"])
	// 工资默认一个数字都不给，点「查看」才有金额。
	require.NotContains(t, item, "salary")
	require.Contains(t, []string{"6800.00", "6800"}, x.openMasked16(t, q, item, "salary"))
	require.NotContains(t, item, "photoUrl")
	require.NotContains(t, item, "companies")
}

// TestPERPage0003DetailRestricted 无权字段和隐藏记录条数均不回传。
func TestPERPage0003DetailRestricted(t *testing.T) {
	_, item := pageRoster3(t, dailyCatalog61)
	for _, key := range []string{"events", "hidden", "salary", "salaryUnit", "noteVersion", "photos", "companies"} {
		require.NotContains(t, item, key)
	}
	// 遮住项只列有权的卡号，不提示还有工资。
	require.NotContains(t, maskOf16(item), "salary")
	require.Contains(t, maskOf16(item), "bank.number")
}
