// 实测交接表与同版 OpenAPI 应逐口对应。检查不需要启用数据库。
package server_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestPER0072Contract 任何路径、消息锚点、示例或错误处理缺失均阻止交接。
func TestPER0072Contract(t *testing.T) {
	root := perRoutesRoot(t)
	dir := filepath.Dir(filepath.Join(root, perRoutesDocFile))
	doc, err := os.ReadFile(filepath.Join(dir, "PER-entry-contract.md"))
	ensure(t, err)
	main, err := os.ReadFile(filepath.Join(root, perRoutesDocFile))
	ensure(t, err)
	if !strings.Contains(string(main), "PER-entry-contract.md#http-0070") {
		t.Error("主契约未链接逐口实测表")
	}
	// 历史接口取原 OpenAPI 清单，增量服务按生成描述符核对。
	rows := append(perRoutesOpenAPI(t, root), allAdded66(t)...)
	body := string(doc)
	table := contractTable72(t, body)
	if len(table) != len(rows) {
		t.Fatalf("实测表 %d 口，协议 %d 口", len(table), len(rows))
	}
	for _, r := range rows {
		checkContract72(t, r, table[r.rpc], body)
	}
}

// contractTable72 只取以 RPC 名开头的实测行，不将历史表或字段字典误认成操作。
func contractTable72(t *testing.T, doc string) map[string][]string {
	t.Helper()
	rows := map[string][]string{}
	for _, line := range strings.Split(doc, "\n") {
		if !strings.HasPrefix(line, "| `") || !strings.Contains(line, " | `/admin/v1/") {
			continue
		}
		cells := strings.Split(strings.TrimSuffix(strings.TrimPrefix(line, "| "), " |"), " | ")
		key := strings.Trim(cells[0], "`")
		if len(cells) != 6 || rows[key] != nil {
			t.Fatalf("交接表列数或操作重复 %s", key)
		}
		rows[key] = cells
	}
	return rows
}

// checkContract72 核方法、路径、输入、输出、前置条件、合成请求和实测状态。
func checkContract72(t *testing.T, r perRouteRow, cells []string, doc string) {
	t.Helper()
	if len(cells) != 6 || cells[1] != "`"+r.path+"` "+r.method || cells[3] == "" || cells[5] == "" {
		t.Fatalf("%s 缺少路径、方法、权限或结果", r.rpc)
	}
	for _, msg := range []string{r.in, r.out} {
		// 唯一的 GET 在生成文件中没有请求消息。
		if msg == "" && r.method == "GET" && strings.HasPrefix(cells[2], "无正文") {
			continue
		}
		id := "msg-" + strings.ToLower(msg)
		if !strings.Contains(cells[2], "["+msg+"](#"+id+")") || !strings.Contains(doc, `id="`+id+`"`) {
			t.Errorf("%s 消息或字段索引不符 %s", r.rpc, msg)
		}
	}
	// GET 不带正文，其他入口至少给出可解析的合成对象。
	sample := strings.Trim(cells[4], "`")
	if r.method == "GET" && sample != "无正文" || r.method == "POST" && (!strings.HasPrefix(sample, "{") || !json.Valid([]byte(sample))) {
		t.Errorf("%s 示例不符", r.rpc)
	}
}
