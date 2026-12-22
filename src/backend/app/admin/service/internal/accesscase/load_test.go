// 加载受控合成案例时区分租户、账套和实际文件入口。
package accesscase

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const sampleFile = `{"tenantId":1,"bookId":"3","id":"case-1","title":"合成导出","itemId":"export.download","objectId":"o1","day":"2027-04-10","state":"ready","maker":"staff-1","subject":"other","filename":"sample-1.txt","fields":{"wage":["masked","export"]},"text":"不可提前披露的原文"}`

// publish 仅向当前测试的隔离路径写入合成材料。
func publish(t *testing.T, body string) {
	t.Helper()
	name := filepath.Join(t.TempDir(), "cases.json")
	if err := os.WriteFile(name, []byte(body), 0600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PLAT_ACCESS_CASE_FILE", name)
}

// TestLoad 对象标识仅在所属企业和账套唯一，其他账套同号不共享。
func TestLoad(t *testing.T) {
	t.Setenv("PLAT_ACCESS_CASE_FILE", "")
	if cases, err := Load(1, 3); err != nil || len(cases) > 0 {
		t.Fatal("未配置时应没有可用案例", err)
	}
	other := strings.Replace(sampleFile, `"bookId":"3"`, `"bookId":"4"`, 1)
	publish(t, "["+sampleFile+","+other+"]")
	rows, err := Load(1, 3)
	if err != nil || len(rows) != 1 || rows[0].BookID != 3 {
		t.Fatal("账套隔离失败", err)
	}
	checkSummary(t, rows[0])
	if rows, err = Load(2, 3); err != nil || len(rows) > 0 {
		t.Fatal("其他企业案例可见", err)
	}
}

// checkSummary 列表只展示安全元数据。
func checkSummary(t *testing.T, c Case) {
	t.Helper()
	view := c.View()
	if !view.Download || view.Id != c.ID || view.ObjectId != c.ObjectID || view.ItemId != c.ItemID {
		t.Fatal("案例编号或类型不符", view)
	}
	for _, hidden := range []string{c.Maker, c.Subject, c.Filename, c.Text, "wage"} {
		if strings.Contains(view.String(), hidden) {
			t.Fatal("列表泄露了核准材料")
		}
	}

}

// TestRejectDocument 全量核验先于目标筛选，不接受重复、受损或尾随内容。
func TestRejectDocument(t *testing.T) {
	valid := "[" + sampleFile + "]"
	for _, bad := range []string{"null", sampleFile, valid + valid, strings.Repeat(" ", 1<<20) + valid, "[" + sampleFile + "," + sampleFile + "]",
		strings.Replace(valid, `"tenantId":1`, `"tenantId":1,"tenantId":2`, 1),
		strings.Replace(valid, `"tenantId":1`, `"tenantId":1,"TenantId":2`, 1),
		strings.Replace(valid, `"objectId":"o1"`, `"objectId":"o1","extra":"x"`, 1),
		strings.Replace(valid, `"bookId":"3"`, `"bookId":3`, 1), strings.Replace(valid, `"bookId":"3"`, `"bookId":"03"`, 1),
		strings.Replace(valid, "2027-04-10", "2027-02-29", 1), strings.Replace(valid, "ready", "*", 1)} {
		publish(t, bad)
		if rows, err := Load(1, 3); err == nil || len(rows) > 0 {
			t.Fatal("非法案例返回了可用数据")
		}
	}
}

// TestRejectFile 案例文件不能冒充路径、脚本、其他动作或未核准的导出目的。
func TestRejectFile(t *testing.T) {
	for _, name := range []string{"../data.txt", "C:/data.txt", "fake.exe", "data.txt.exe", "bad\\nname.txt", "name.txt.txt", "fake.txt/", "nul.txt"} {
		publish(t, "["+strings.Replace(sampleFile, "sample-1.txt", name, 1)+"]")
		if _, err := Load(1, 3); err == nil {
			t.Error("非法文件名可用", name)
		}
	}
	for _, bad := range []string{strings.Replace(sampleFile, "export.download", "file.read", 1), strings.Replace(sampleFile, `"masked","export"`, `"masked"`, 1)} {
		publish(t, "["+bad+"]")
		if _, err := Load(1, 3); err == nil {
			t.Error("非导出事项被用于下载")
		}
	}
}
