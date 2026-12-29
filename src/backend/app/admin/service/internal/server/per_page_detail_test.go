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

// TestPERPage0003Detail 展示当日岗位、阶段和原金额，不回传照片地址。
func TestPERPage0003Detail(t *testing.T) {
	row, item := pageRoster3(t, detailCatalog3)
	require.NotContains(t, row, "posts")
	require.Len(t, item["posts"], 1)
	post := item["posts"].([]any)[0].(object)
	require.Equal(t, "PRIMARY", post["kind"])
	require.Equal(t, row["names"].(object)["position"], post["names"].(object)["position"])
	require.NotEmpty(t, post["from"])
	require.NotEmpty(t, item["events"])
	require.Equal(t, "0", item["noteVersion"])
	require.NotEmpty(t, item["salaryUnit"])
	require.Contains(t, []any{"6800.00", "6800"}, item["salary"])
	require.NotContains(t, item, "photoUrl")
	require.NotContains(t, item, "companies")
}

// TestPERPage0003DetailRestricted 无权字段和隐藏记录条数均不回传。
func TestPERPage0003DetailRestricted(t *testing.T) {
	_, item := pageRoster3(t, dailyCatalog61)
	for _, key := range []string{"events", "hidden", "salary", "salaryUnit", "noteVersion", "photos", "companies"} {
		require.NotContains(t, item, key)
	}
}
