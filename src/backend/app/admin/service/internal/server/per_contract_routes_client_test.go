// 前端客户端核对：逐服务解析真实生成的 admin/service/v1/index.ts 的接口段与工厂段。
package server_test

import (
	"maps"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// perClientService 是目标服务在生成客户端中的名称。
const perClientService = "EnterprisePersonnel"

// perClientPrefix 是生成客户端中人员源消息类型统一使用的前缀。
const perClientPrefix = "hcmservicev1_"

// perClient 保存扫描生成客户端时的状态。
type perClient struct {
	service string                 // 当前目标服务名
	t       *testing.T             // 用于报告结构问题
	part    string                 // 当前段落：interface、factory 或空
	iface   map[string]perRouteRow // 接口段按 RPC 名记录的输入与返回类型
	facts   map[string]perRouteRow // 工厂段按 RPC 名记录的路径、协议方法与返回类型
	svc     string                 // 工厂段当前方法块元信息里的服务名
	open    perRouteRow            // 接口段中已读到方法名、尚待补全类型的方法
	cur     perRouteRow            // 工厂段当前方法块
}

// perRoutesClient 解析真实生成的管理端客户端，返回 EnterprisePersonnel 每个方法对应的契约行。
func perRoutesClient(t *testing.T, root string) []perRouteRow {
	t.Helper()
	return perServiceClient(t, root, perClientService)
}

// perServiceClient 接口段、工厂段和元信息必须同时是指定服务。
func perServiceClient(t *testing.T, root, name string) []perRouteRow {
	t.Helper()
	x := perClient{t: t, service: name, iface: map[string]perRouteRow{}, facts: map[string]perRouteRow{}}
	// 逐行扫描，进入目标接口段或工厂段后才识别方法。
	for _, line := range perRoutesLines(t, filepath.Join(root, perRoutesClientFile)) {
		x.step(strings.TrimSpace(line))
	}
	// 两段都没有读到，说明生成客户端尚未包含人员服务。
	if len(x.iface) == 0 && len(x.facts) == 0 {
		t.Fatalf("生成的客户端 %s 中没有 %s", perRoutesClientFile, name)
	}
	return x.rows()
}

// step 处理生成客户端的一行：接口段与工厂段的起止在这里判断，段内的方法行分派给各自的处理。
func (x *perClient) step(text string) {
	switch {
	// 只进入目标服务的接口段与工厂段，其他服务的同名方法不受影响。
	case text == "export interface "+x.service+" {":
		x.part = "interface"
	case strings.HasPrefix(text, "export function create"+x.service+"Client("):
		x.part = "factory"
	// 顶格右花括号结束当前段。
	case text == "}" && x.part != "":
		x.part = ""
	case x.part == "interface":
		x.declare(text)
	case x.part == "factory":
		x.factory(text)
	}
}

// declare 处理接口段的一行：方法名、请求类型与返回类型三行合成一个方法声明。
func (x *perClient) declare(text string) {
	// 空行与注释行不参与。
	if text == "" || strings.HasPrefix(text, "//") {
		return
	}
	switch {
	// 以左括号结尾的是方法名行。
	case strings.HasSuffix(text, "("):
		x.open = perRouteRow{rpc: perClientInner(text, "", "(")}
	// 请求类型行。
	case strings.HasPrefix(text, "request: "+perClientPrefix):
		x.open.in = perClientInner(text, "request: "+perClientPrefix, ",")
	// 返回类型行，至此一个方法声明完整。
	case strings.HasPrefix(text, "): Promise<"+perClientPrefix):
		x.open.out = perClientInner(text, "): Promise<"+perClientPrefix, ">")
		x.iface[x.open.rpc] = x.open
	}
}

// factory 处理工厂段的一行：方法名、路径、协议方法与返回类型依次记录，块结束时收尾。
func (x *perClient) factory(text string) {
	switch {
	// 以“) {”结尾的是方法块的起点。
	case strings.HasSuffix(text, ") {"):
		x.cur = perRouteRow{rpc: perClientInner(text, "", "(")}
	case strings.HasPrefix(text, "const path = `"):
		x.cur.path = perClientInner(text, "const path = `", "`;")
	case strings.HasPrefix(text, "return transport.unary(path, '"):
		x.cur.method = perClientInner(text, "return transport.unary(path, '", "'")
	case strings.HasPrefix(text, "service: '"):
		x.svc = perClientInner(text, "service: '", "'")
	// 以“}) as Promise<”开头的是返回类型行，“},”结束方法块。
	case strings.HasPrefix(text, "}) as Promise<"+perClientPrefix):
		x.cur.out = perClientInner(text, "}) as Promise<"+perClientPrefix, ">")
	case text == "},":
		x.closed()
	}
}

// closed 在工厂段一个方法块结束时记录它，并核对元信息里的服务名仍是人员服务。
func (x *perClient) closed() {
	// 元信息里的服务名必须是人员服务。
	if x.svc != x.service {
		x.t.Errorf("前端客户端 %s 的元信息指向服务 %q", x.cur.rpc, x.svc)
	}
	x.facts[x.cur.rpc] = x.cur
}

// rows 合并接口段与工厂段：按 RPC 名一一对应，两边都有才构成契约行。
func (x *perClient) rows() []perRouteRow {
	var rows []perRouteRow
	// 按 RPC 名排序，保证差异报告的顺序稳定。
	for _, name := range slices.Sorted(maps.Keys(x.facts)) {
		rows = append(rows, x.join(name)...)
	}
	// 接口段有而工厂段没有的方法同样要报告。
	for _, name := range slices.Sorted(maps.Keys(x.iface)) {
		if _, ok := x.facts[name]; !ok {
			x.t.Errorf("前端客户端工厂缺少方法 %s", name)
		}
	}
	return rows
}

// join 把一个 RPC 的接口声明与工厂实现合成契约行，并核对两段的返回类型一致。
func (x *perClient) join(name string) []perRouteRow {
	f := x.facts[name]
	i, ok := x.iface[name]
	// 接口段缺少声明时无法得知输入类型，只报告并保留工厂实现供比对。
	if !ok {
		x.t.Errorf("前端客户端接口缺少方法 %s", name)
		return []perRouteRow{{f.method, f.path, name, "", f.out}}
	}
	// 两段的返回类型必须一致。
	if i.out != f.out {
		x.t.Errorf("前端客户端 %s 的返回类型在接口与工厂中不一致", name)
	}
	return []perRouteRow{{f.method, f.path, name, i.in, f.out}}
}

// perClientInner 取出文本中位于 start 与 end 标记之间的部分，找不到标记时返回空串。
func perClientInner(text, start, end string) string {
	i := strings.Index(text, start)
	// 起始标记缺失即视为无法识别。
	if i < 0 {
		return ""
	}
	rest := text[i+len(start):]
	// 结束标记缺失同样视为无法识别。
	if j := strings.Index(rest, end); j >= 0 {
		return rest[:j]
	}
	return ""
}
