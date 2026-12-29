// 用工类型生效前后按同一工作和日期核对两种花名册。
package server_test

import (
	"testing"

	"github.com/stretchr/testify/require"
)

// TestPERDailyRelationChange 全职改兼职工并同时更换工资组，审批和执行均使用正式流程。
func TestPERDailyRelationChange(t *testing.T) {
	ext := func(rows []object) []object { return detailCatalog3(moveCatalog7(rows)) }
	a := beginMoveWithCatalog45(t, formalApplicant0037{Name: "合成用工员"}, ext)
	a.term7(t, "relation_change")
	a.grant7(t, a.reader, "handle", "a")
	a.nextGroup47(t, a.entry.AddDate(0, 0, 1))
	a.advance7(t, 1)
	q := a.action7(1)
	q["relation"], q["occupy"], q["payGroup"] = "PART_TIME", true, "pay3"
	a.apply7(t, a.send7(t, relationChange46, q))
	// 生效后重查昨天，不能以当前值覆盖历史。
	for _, day := range []int{0, 1, 2} {
		if day == 2 {
			a.advance7(t, day)
		}
		t.Run(a.date7(day), func(t *testing.T) {
			t.Run("日名册", func(t *testing.T) { a.checkRelationDay(t, day) })
			t.Run("普通名册", func(t *testing.T) { a.relationFilters(t, day) })
		})
	}
}

// checkRelationDay 同一查询日的显示值、筛选和统计均以实际生效期间为准。
func (a *formalMove7) checkRelationDay(t *testing.T, day int) {
	t.Helper()
	relation, label, group := "FULL_TIME", "全职", "pay2"
	if day > 0 {
		relation, label, group = "PART_TIME", "兼职工", "pay3"
	}
	q := object{"tab": "ACTIVE", "search": "合成用工员", "day": a.date7(day)}
	p := a.reader.call(t, dailyPath61+"list", q, 200)
	require.Len(t, p["items"], 1)
	row := p["items"].([]any)[0].(object)
	q["key"], q["snapshot"] = row["key"], p["snapshot"]
	d := a.reader.call(t, dailyPath61+"detail", q, 200)
	// 只使用服务端签发的行键，不从表中重建员工定位。
	for _, item := range []object{row, d["items"].([]any)[0].(object)} {
		require.Equal(t, group, item["fields"].(object)["payGroup"])
		require.Equal(t, relation, item["fields"].(object)["relation"])
		require.Equal(t, label, item["names"].(object)["relation"])
		require.Equal(t, a.date7(0), item["fields"].(object)["date"])
	}
}

// relationFilters 按工号和用工类型查询时，只统计命中的工作。
func (a *formalMove7) relationFilters(t *testing.T, day int) {
	t.Helper()
	relation := "FULL_TIME"
	if day > 0 {
		relation = "PART_TIME"
	}
	for _, value := range []string{"FULL_TIME", "PART_TIME"} {
		q := object{"day": a.date7(day), "staffNo": "ST00001", "relation": value}
		want := 0
		if value == relation {
			want = 1
		}
		page := rosterQuery(t, a.reader, q)
		require.Len(t, page["items"], want)
		// 使用任职段带出的部门，与日名册一致。
		if want > 0 {
			row := page["items"].([]any)[0].(object)
			require.Equal(t, relation, row["relation"])
			require.Equal(t, "4001", row["department"])
		}
	}
}
