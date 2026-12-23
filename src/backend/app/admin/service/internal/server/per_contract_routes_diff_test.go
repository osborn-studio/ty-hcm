// 契约比对：把一处来源的行对回契约表，多余、重复、缺项和字段不符都逐条报告而不中断。
package server_test

import (
	"net/http"
	"testing"
)

// perRoutesIndex 以完整路径为键建立契约表索引，各来源都按路径对回。
func perRoutesIndex(want []perRouteRow) map[string]perRouteRow {
	index := make(map[string]perRouteRow, len(want))
	// 逐行入索引；重复路径由调用方另行核对数量。
	for _, w := range want {
		index[w.path] = w
	}
	return index
}

// perRouteDiff 把一处来源的行对回契约表，全部差异一次报告完。
func perRouteDiff(t *testing.T, src string, want, got []perRouteRow) {
	t.Helper()
	// 来源的每一行都必须对上唯一一条契约行。
	seen := perRouteSeen(t, src, perRoutesIndex(want), got)
	// 契约表中没有被来源覆盖的行即为缺项。
	for _, w := range want {
		if !seen[w.path] {
			t.Errorf("%s 缺少 %s %s（%s）", src, w.method, w.path, w.rpc)
		}
	}
}

// perRouteSeen 逐行核对来源并返回其中出现过的路径，重复与多余在这里报告。
func perRouteSeen(t *testing.T, src string, index map[string]perRouteRow, got []perRouteRow) map[string]bool {
	t.Helper()
	seen := map[string]bool{}
	// 路径是唯一键，同一路径在来源中只允许出现一次。
	for _, g := range got {
		// 重复的行只报告原因，不再进入字段比对。
		if seen[g.path] {
			t.Errorf("%s 重复声明 %s %s", src, g.method, g.path)
		} else {
			perRouteOne(t, src, index[g.path], g)
		}
		seen[g.path] = true
	}
	return seen
}

// perRouteOne 核对来源的一行：没有路径或路径不在契约表内的行是多余入口，其余逐字段比对。
func perRouteOne(t *testing.T, src string, w, g perRouteRow) {
	t.Helper()
	// 索引里查不到时取到的是零值，其路径为空串。
	if w.path == "" {
		// 连路径都没有的行，说明该 RPC 没有对外入口。
		if g.path == "" {
			t.Errorf("%s 的 RPC %s 没有声明 HTTP 路径", src, g.rpc)
			return
		}
		t.Errorf("%s 多出 %s %s（%s）", src, g.method, g.path, g.rpc)
		return
	}
	perRouteFields(t, src, w, g)
}

// perRouteFields 逐项比对协议方法、RPC 名及两端消息短名，只报告不一致的项。
func perRouteFields(t *testing.T, src string, w, g perRouteRow) {
	t.Helper()
	// 协议方法与 RPC 名必须与契约行完全一致。
	if g.method != w.method || g.rpc != w.rpc {
		t.Errorf("%s %s 应为 %s %s，实际 %s %s", src, w.path, w.method, w.rpc, g.method, g.rpc)
	}
	// 返回消息短名必须一致。
	if g.out != w.out {
		t.Errorf("%s %s 返回消息应为 %s，实际 %q", src, w.path, w.out, g.out)
	}
	// GET 不带请求体，来源没有声明输入消息时不算不符；POST 必须一致。
	if g.in != w.in && (w.method != http.MethodGet || g.in != "") {
		t.Errorf("%s %s 输入消息应为 %s，实际 %q", src, w.path, w.in, g.in)
	}
}
