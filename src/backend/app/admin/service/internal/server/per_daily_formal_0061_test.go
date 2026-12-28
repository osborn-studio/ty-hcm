// 空库从首位员工和正常新人入职读取每日名册，无手造工作、工资或期间。
package server_test

import (
	"github.com/stretchr/testify/require"
	"testing"
)

// dailyPath61 独立的按日花名册路径。
const dailyPath61 = "enterprise-personnel-daily/"

// dailyCatalog61 经办和文件权限分别取得，每个原文字段显式列出。
func dailyCatalog61(items []object) []object {
	fields := object{}
	for _, k := range []string{"staffNo", "name", "status", "store", "company", "department", "position", "date", "relation", "payGroup", "phone", "bank.name", "bank.number"} {
		fields[k] = []string{"read"}
	}
	profile := object{"fields": fields, "states": []string{"ACTIVE", "ARRIVAL", "APPROVING", "EXIT"}}
	items = append(items, object{"id": "per.handle", "resource": "personnel", "action": "handle", "name": "名册经办", "objects": items[0]["objects"], "profile": profile})
	// 生成和下载不可共用资格。
	for _, v := range [][2]string{{"export", "write"}, {"export_download", "read"}} {
		p := object{"fields": object{"file": []string{v[1]}}, "states": []string{"STATELESS"}}
		items = append(items, object{"id": "per." + v[0], "resource": "personnel", "action": v[0], "name": "名册" + v[0], "objects": items[0]["objects"], "profile": p})
	}
	return items
}

// TestPER0061FormalDaily 待填写不计入待入职，已终审单独列出，办完只出现一次。
func TestPER0061FormalDaily(t *testing.T) {
	x := startFormalWith0037(t, formalOptions0037{Extend: dailyCatalog61})
	perDirect(t, x.fixture, x.maker.User.UserID, "handle")
	d := x.register0037(t)
	checkDaily61(t, x, "ACTIVE", 1)
	checkDaily61(t, x, "PENDING", 0)
	v, ap := x.approve0037(t, d)
	p := checkDaily61(t, x, "PENDING", 1)
	require.Equal(t, "PENDING_ARRIVAL", p["items"].([]any)[0].(object)["progress"])
	checkDaily61(t, x, "ACTIVE", 1)
	// 办成后从真实工作读，不再占用待办名额。
	x.arrive0037(t, v, ap)
	checkDaily61(t, x, "PENDING", 0)
	page := checkDaily61(t, x, "ACTIVE", 2)
	require.Equal(t, float64(2), page["jobs"])
	require.Equal(t, float64(2), page["segments"])
	require.NotEmpty(t, page["snapshot"])
}

// checkDaily61 客户端只提供页签和业务日。
func checkDaily61(t *testing.T, x *formal0037, tab string, n int) object {
	t.Helper()
	q := object{"day": x.day, "tab": tab}
	p := x.reader.call(t, dailyPath61+"list", q, 200)
	require.Equal(t, float64(n), p["total"])
	require.Equal(t, n, sizeOf(p["items"]))
	return p
}
