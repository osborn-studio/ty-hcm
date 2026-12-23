// 源定义核对：解析管理端绑定 i_enterprise_personnel.proto 中 EnterprisePersonnel 服务块内的每个 RPC。
package server_test

import (
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// perProtoService 是目标服务块在源定义中的声明起点。
const perProtoService = "service EnterprisePersonnel "

// perProtoRPC 匹配一个 RPC 声明里的名称、输入消息与返回消息。
var perProtoRPC = regexp.MustCompile(`rpc\s+(\w+)\s*\(\s*([\w.]+)\s*\)\s*returns\s*\(\s*([\w.]+)\s*\)`)

// perProtoHTTP 匹配 google.api.http 规则里的协议方法与路径。
var perProtoHTTP = regexp.MustCompile(`\b(post|get|put|delete|patch)\s*:\s*"([^"]*)"`)

// perProtoScan 保存扫描源定义时的状态，只收集目标服务块内的 RPC。
type perProtoScan struct {
	opened bool          // 是否遇到过目标服务块
	inside bool          // 当前是否在目标服务块内
	block  []string      // 当前 RPC 块内已收集的文本行
	rows   []perRouteRow // 已整理出的契约行
}

// perRoutesProto 解析源定义，返回 EnterprisePersonnel 服务块内每个 RPC 对应的契约行。
func perRoutesProto(t *testing.T, root string) []perRouteRow {
	t.Helper()
	x := perProtoScan{}
	// 逐行扫描：先去掉注释，缩进保留给块边界判断。
	for _, line := range perRoutesLines(t, filepath.Join(root, perRoutesProtoFile)) {
		x.step(strings.SplitN(line, "//", 2)[0])
	}
	// 文件结束时尚未收尾的 RPC 块一并整理，避免漏掉最后一条。
	x.finish()
	if !x.opened {
		t.Fatalf("源定义中没有 service EnterprisePersonnel 块")
	}
	return x.rows
}

// step 处理源定义的一行：服务声明行切换块状态，其余只在目标服务块内收集。
func (x *perProtoScan) step(line string) {
	text := strings.TrimSpace(line)
	// 只进入 EnterprisePersonnel 服务块，文件里的其他服务不受影响。
	if strings.HasPrefix(text, "service ") {
		x.opened = x.opened || strings.HasPrefix(text, perProtoService)
		x.inside = strings.HasPrefix(text, perProtoService)
		return
	}
	// 块外的文本一律跳过。
	if x.inside {
		x.collect(line)
	}
}

// collect 在服务块内收集当前 RPC 的文本行，由 step 保证只在块内调用。
func (x *perProtoScan) collect(raw string) {
	text := strings.TrimSpace(raw)
	// 顶格右花括号结束整个服务块。
	if raw == "}" {
		x.inside = false
		return
	}
	// 只从 rpc 起点开始收集，服务级的其他语句不参与。
	if len(x.block) == 0 && !strings.HasPrefix(text, "rpc ") {
		return
	}
	x.block = append(x.block, text)
	// 缩进的右花括号结束当前 RPC 块，立即整理成契约行。
	if text == "}" {
		x.finish()
	}
}

// finish 把已收集的 RPC 文本整理成契约行；没有内容时不产生行。
func (x *perProtoScan) finish() {
	// 没有收集到 rpc 文本时直接返回。
	if len(x.block) == 0 {
		return
	}
	x.rows = append(x.rows, perProtoRow(strings.Join(x.block, " ")))
	x.block = nil
}

// perProtoRow 把一个 RPC 块的文本整理成契约行，声明缺失的部分留空交给比对环节报告。
func perProtoRow(text string) perRouteRow {
	var r perRouteRow
	// 先取出 RPC 名与两端消息，再从 HTTP 规则取出协议方法与路径。
	if m := perProtoRPC.FindStringSubmatch(text); len(m) == 4 {
		r.rpc, r.in, r.out = m[1], perProtoShort(m[2]), perProtoShort(m[3])
	}
	// 未声明 HTTP 规则的 RPC 没有对外入口。
	if h := perProtoHTTP.FindStringSubmatch(text); len(h) == 3 {
		r.method, r.path = strings.ToUpper(h[1]), h[2]
	}
	return r
}

// perProtoShort 把 hcm.service.v1 下的消息名缩成短名，其他包的消息保留全名以便暴露。
func perProtoShort(name string) string {
	return strings.TrimPrefix(name, "hcm.service.v1.")
}
