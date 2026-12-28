// OpenAPI 核对：解析真实生成的 openapi.yaml，只取人员前缀下的路径块，并确认其他路径下没有人员操作。
package server_test

import (
	"net/http"
	"path/filepath"
	"strings"
	"testing"
)

// perOpenAPI 保存扫描 OpenAPI 时的状态。
type perOpenAPI struct {
	service  string                 // 目标服务，标签、操作名前缀须一致
	separate map[string]perRouteRow // 由 0066 逐服务另行核对的全部独立入口
	paths    map[string]perRouteRow // 增量服务的唯一路径清单，原服务仍核整个前缀
	t        *testing.T             // 用于报告结构问题
	open     bool                   // 当前路径块是否属于人员服务
	want     string                 // 下一处引用所属的位置：in、out 或 other
	block    perOpenAPIBlock        // 当前人员路径块
	rows     []perRouteRow          // 已整理出的契约行
	marks    int                    // 全文以 EnterprisePersonnel_ 开头的操作名行数
	tagged   int                    // 全文标签为 EnterprisePersonnel 的行数
}

// perOpenAPIBlock 是一条人员路径块内已识别的内容。
type perOpenAPIBlock struct {
	row     perRouteRow // 协议方法、路径、RPC 名及两端消息
	request bool        // 是否声明了请求体
	tag     bool        // 是否带有 EnterprisePersonnel 标签
	verbs   int         // 声明的协议方法行数
}

// perRoutesOpenAPI 解析真实生成的 OpenAPI，返回人员前缀下每个路径块对应的契约行。
func perRoutesOpenAPI(t *testing.T, root string) []perRouteRow {
	t.Helper()
	return perServiceOpenAPI(t, root, "EnterprisePersonnel", perRoutesIndex(perRoutesContract()))
}

// perServiceOpenAPI 逐服务复用原有的路径、消息、标签和全文计数检查。
func perServiceOpenAPI(t *testing.T, root, name string, paths map[string]perRouteRow) []perRouteRow {
	t.Helper()
	x := perOpenAPI{t: t, service: name, paths: paths}
	if paths == nil {
		x.separate = perRoutesIndex(allAdded66(t))
	}
	// 逐行扫描整个文件，人员路径块之外只计数不做比对。
	for _, line := range perRoutesLines(t, filepath.Join(root, perRoutesOpenAPIFile)) {
		x.step(line)
	}
	x.close()
	// 人员操作名或标签出现在人员前缀之外，说明有入口挂在了别的路径下。
	if x.marks != len(x.rows) || x.tagged != len(x.rows) {
		t.Errorf("OpenAPI 中 %s 的操作名 %d 处、标签 %d 处，对应 %d 条路径", name, x.marks, x.tagged, len(x.rows))
	}
	return x.rows
}

// step 处理 OpenAPI 的一行：路径行切换当前块，其余只在人员路径块内识别。
func (x *perOpenAPI) step(line string) {
	text := strings.TrimSpace(line)
	// 全文计数人员的操作名与标签，用来发现挂在其他路径下的人员操作。
	x.count(text)
	// 恰好四个空格缩进的是路径行。
	if path, ok := perOpenAPIPath(line); ok {
		x.close()
		// 同前缀内只分出已登记到独立服务的路径，其他陌生路径仍报多出。
		_, separate := x.separate[path]
		x.open, x.block = !separate && strings.HasPrefix(path, perRoutesPrefix), perOpenAPIBlock{row: perRouteRow{path: path}}
		if x.paths != nil {
			_, x.open = x.paths[path]
		}
		return
	}
	if x.open {
		x.take(text, line)
	}
}

// count 全文累计人员的操作名与标签，之后与人员前缀下的路径数比对。
func (x *perOpenAPI) count(text string) {
	// 操作名以服务名加下划线开头。
	if strings.HasPrefix(text, "operationId: "+x.service+"_") {
		x.marks++
	}
	// 标签行形如“- EnterprisePersonnel”。
	if text == "- "+x.service {
		x.tagged++
	}
}

// perOpenAPIPath 识别 paths 下恰好四个空格缩进的路径行，返回去掉冒号的路径。
func perOpenAPIPath(line string) (string, bool) {
	// 五个及以上空格缩进的是方法或属性行。
	if !strings.HasPrefix(line, "    ") || strings.HasPrefix(line, "     ") {
		return "", false
	}
	return strings.TrimSuffix(strings.TrimSpace(line), ":"), true
}

// take 在人员路径块内识别协议方法行，其余属性行交给 field 处理。
func (x *perOpenAPI) take(text, line string) {
	// 恰好八个空格缩进的是协议方法行。
	if strings.HasPrefix(line, "        ") && !strings.HasPrefix(line, "         ") && text != "" {
		x.block.row.method = strings.ToUpper(strings.TrimSuffix(text, ":"))
		x.block.verbs++
		return
	}
	x.field(text)
}

// field 在人员路径块内识别标签、操作名和引用，引用按其所处的请求体、200 返回或默认错误分别归位。
func (x *perOpenAPI) field(text string) {
	switch {
	// 标签必须指向人员服务，操作名去掉服务前缀后就是 RPC 名。
	case text == "- "+x.service:
		x.block.tag = true
	case strings.HasPrefix(text, "operationId: "):
		x.block.row.rpc = strings.TrimPrefix(strings.TrimPrefix(text, "operationId: "), x.service+"_")
	// 请求体、200 返回与默认错误三处引用依次出现，按位置归位。
	case text == "requestBody:":
		x.block.request, x.want = true, "in"
	case text == `"200":`:
		x.want = "out"
	case text == "default:":
		x.want = "other"
	case strings.HasPrefix(text, "$ref: "):
		perOpenAPISet(&x.block.row, x.want, perOpenAPISchema(text))
	}
}

// perOpenAPISchema 取出引用指向的模式名，即消息短名。
func perOpenAPISchema(text string) string {
	return strings.TrimSuffix(strings.TrimPrefix(text, "$ref: '#/components/schemas/"), "'")
}

// perOpenAPISet 把一处引用按位置写入契约行；默认错误响应的引用不参与契约。
func perOpenAPISet(r *perRouteRow, want, name string) {
	switch want {
	// 请求体引用的是输入消息。
	case "in":
		r.in = name
	// 200 响应引用的是返回消息。
	case "out":
		r.out = name
	}
}

// close 收尾当前人员路径块：先核对结构，再并入结果。
func (x *perOpenAPI) close() {
	// 非人员路径的块直接略过。
	if !x.open {
		return
	}
	x.open = false
	x.check()
	x.rows = append(x.rows, x.block.row)
}

// check 核对当前路径块的结构：协议方法唯一，请求体只随 POST 出现，标签必须指向人员服务。
func (x *perOpenAPI) check() {
	row := x.block.row
	// 同一路径只应声明一个协议方法。
	if x.block.verbs != 1 {
		x.t.Errorf("OpenAPI %s 声明了 %d 个协议方法", row.path, x.block.verbs)
	}
	// 请求体只应出现在 POST 上；GET 的输入是空消息，没有 HTTP 表示。
	if x.block.request != (row.method == http.MethodPost) {
		x.t.Errorf("OpenAPI %s %s 的请求体声明与协议方法不符", row.method, row.path)
	}
	// 标签必须指向人员服务。
	if !x.block.tag {
		x.t.Errorf("OpenAPI %s %s 未标记为 %s", row.method, row.path, x.service)
	}
}
