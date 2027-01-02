// 两家公司各有模板时，填错公司或门店要写明是哪一项，也不能让人借提示打听别家公司的登记号。
package server_test

import (
	"fmt"
	"maps"
	"testing"

	"github.com/stretchr/testify/require"
	"go-wind-admin/app/admin/service/internal/perfile"
)

// issues58 取一行的全部问题，键为列号，值为页面显示的问题和改法。
func issues58(t *testing.T, out object, row int) map[int]string {
	t.Helper()
	found := map[int]string{}
	items, _ := out["issues"].([]any)
	for _, item := range items {
		v := item.(object)
		if int(v["row"].(float64)) != row {
			continue
		}
		require.NotEmpty(t, v["fix"])
		found[int(v["column"].(float64))] = fmt.Sprint(v["problem"], "：", v["fix"])
	}
	return found
}

// matchSetup58 为同一门店的两家公司各发一份模板，返回甲公司的填好名单和乙公司的一个登记号。
func matchSetup58(t *testing.T) (*formal0037, []perfile.Sheet, string) {
	t.Helper()
	x := startFormalWith0037(t, formalOptions0037{Extend: formalIntake57})
	x.secondCompany0037(t)
	spec := intakeTemplate58(t, x, 0)
	x.publish0037(t, "TEMPLATE", "ENTRY", maps.Clone(spec))
	// 两份模板同一门店、同一经办，只有公司不同。
	x.secondPolicy0037(t, "TEMPLATE", "ENTRY", spec)
	mine := hireSheet58(issueIntake58(t, x, "rule-ENTRY", 2), x)
	other := issueIntake58(t, x, "rule-ENTRY-co2", 1)
	return x, mine, other[0].Rows[1][0]
}

// TestPER0058MatchColumns 公司和门店填错时分别指向第 4、5 列，登记号没错就不提登记号。
func TestPER0058MatchColumns(t *testing.T) {
	x, sheet, _ := matchSetup58(t)
	rows := sheet[0].Rows
	rows[1][3], rows[2][4] = "co2", "4002"
	_, out := preview58(t, x, sheet)
	first, second := issues58(t, out, 2), issues58(t, out, 3)
	require.Len(t, first, 1)
	require.Contains(t, first[4], "公司和所选模板不一致")
	require.Len(t, second, 1)
	require.Contains(t, second[5], "门店和所选模板不一致")
	// 下载的问题清单与页面同一位置，都不写填错的公司和门店。
	report := readIntake57(t, out)[0].Rows
	require.Equal(t, []string{"2", "4"}, report[1][:2])
	require.Equal(t, []string{"3", "5"}, report[2][:2])
	require.NotContains(t, fmt.Sprint(out["issues"], out["lines"], report), "co2")
	require.NotContains(t, fmt.Sprint(out["issues"], out["lines"], report), "4002")
}

// TestPER0058MatchPrivate 别家公司的登记号和不存在的登记号提示完全相同，看不出号码在别处有效。
func TestPER0058MatchPrivate(t *testing.T) {
	x, sheet, other := matchSetup58(t)
	rows := sheet[0].Rows
	rows[1][0], rows[2][0] = other, "NOT-ISSUED-0001"
	_, out := preview58(t, x, sheet)
	first := issues58(t, out, 2)
	require.Len(t, first, 1)
	require.Contains(t, first[1], "入职登记号不能用于这份模板")
	require.Equal(t, issues58(t, out, 3), first)
	// 结果里也不回显号码。
	require.NotContains(t, fmt.Sprint(out["issues"], out["lines"]), other)
}
