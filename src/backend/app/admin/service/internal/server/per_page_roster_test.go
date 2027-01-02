// 真实名单、详情和下载文件验证编号与中文名称分离。
package server_test

import (
	"github.com/stretchr/testify/require"
	"testing"
)

// pageRoster3 使用正式启用的首位员工测试同一天的列表和详情。
func pageRoster3(t *testing.T, extend func([]object) []object) (object, object) {
	t.Helper()
	_, row, item := startFormalWith0037(t, formalOptions0037{Extend: extend}).pageOpened3(t)
	return row, item
}

// pageOpened3 另返回打开详情的定位，供同一行点「查看」。
func (x *formal0037) pageOpened3(t *testing.T) (object, object, object) {
	t.Helper()
	openFirst60(t, x)
	perDirect(t, x.fixture, x.maker.User.UserID, "handle")
	page := checkDaily61(t, x, "ACTIVE", 1)
	row := page["items"].([]any)[0].(object)
	q := object{"day": x.day, "tab": "ACTIVE", "snapshot": page["snapshot"], "key": row["key"]}
	detail := x.reader.call(t, dailyPath61+"detail", q, 200)
	return q, row, detail["items"].([]any)[0].(object)
}

// TestPERPage0003RosterNames 请求仍按原始编号，显示名称跟随可见字段。
func TestPERPage0003RosterNames(t *testing.T) {
	row, detail := pageRoster3(t, dailyCatalog61)
	for _, item := range []object{row, detail} {
		require.Equal(t, "4001", item["fields"].(object)["store"])
		require.Equal(t, "post1", item["fields"].(object)["position"])
		require.Contains(t, item, "names")
		require.Equal(t, "一店", item["names"].(object)["store"])
		require.Equal(t, "合成店员", item["names"].(object)["position"])
		require.Equal(t, "名称未设置", item["names"].(object)["payGroup"])
	}
}

// TestPERPage0003RosterExport 下载使用中文列值。
func TestPERPage0003RosterExport(t *testing.T) {
	verifyDailyFile64(t, []string{"store", "position", "payGroup"}, []string{"一店", "合成店员", "名称未设置"})
}
