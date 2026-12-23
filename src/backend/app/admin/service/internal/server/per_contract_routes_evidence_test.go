// 0023 回执核对：契约中的每条路径都有 200、400、401、403 四种状态的真实计数与见证。
package server_test

import (
	// 标准库负责读取、解析并核对回执里的计数与见证。
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// perEvidenceCodes 是交接必须覆盖的四种真实响应：成功、非法请求、未登录与无权。
var perEvidenceCodes = []string{"200", "400", "401", "403"}

// perEvidenceHex 匹配 64 位小写十六进制的 SHA-256 摘要。
var perEvidenceHex = regexp.MustCompile(`^[0-9a-f]{64}$`)

// perRoutesEmptySHA 是空内容的 SHA-256，用来核对“长度为零”与摘要是否自洽。
var perRoutesEmptySHA = fmt.Sprintf("%x", sha256.Sum256(nil))

// perEvidence 是 0023 回执中参与核对的段落。
type perEvidence struct {
	Runs    map[string]perRun           `json:"runs"`    // 各次联验运行
	Counts  map[string]map[string]int   `json:"counts"`  // 各路径各状态的真实响应次数
	Witness map[string]map[string][]any `json:"witness"` // 各路径各状态的一条见证
}

// perRun 是一次联验运行，只保留核对见证所需的测试清单。
type perRun struct {
	Tests map[string]int `json:"tests"` // 该次运行中各测试发出的请求数
}

// perEvidenceSpot 定位一条见证，错误信息只报路径与状态，不回显见证里的摘要。
type perEvidenceSpot struct {
	path string // 契约路径
	code string // HTTP 状态
}

// perRoutesEvidence 逐条路径核对 0023 回执中的计数与见证，并拒绝契约之外的路径。
func perRoutesEvidence(t *testing.T, root string, want []perRouteRow) {
	t.Helper()
	ev := perEvidenceLoad(t, filepath.Join(root, perRoutesEvidenceFile))
	// 每条契约路径都必须有四种状态的真实计数与见证。
	for _, w := range want {
		perEvidencePath(t, ev, w.path)
	}
	// 回执里出现契约之外的路径，说明有入口没有进入交接。
	perEvidenceClosed(t, "计数", ev.Counts, want)
	perEvidenceClosed(t, "见证", ev.Witness, want)
}

// perEvidenceLoad 读取并解析 0023 回执文件。
func perEvidenceLoad(t *testing.T, file string) perEvidence {
	t.Helper()
	raw, err := os.ReadFile(file)
	ensure(t, err)
	var ev perEvidence
	// 三段必须同时存在，缺少任一段都不能当作验收证据。
	if json.Unmarshal(raw, &ev) != nil || len(ev.Runs) == 0 || len(ev.Counts) == 0 || len(ev.Witness) == 0 {
		t.Fatalf("0023 回执 %s 无法解析，或缺少 runs、counts、witness", perRoutesEvidenceFile)
	}
	return ev
}

// perEvidencePath 核对单条路径：四种状态的计数均为正，且见证都能对上运行清单里的测试。
func perEvidencePath(t *testing.T, ev perEvidence, path string) {
	t.Helper()
	// 逐个状态核对，缺哪个就报哪个。
	for _, code := range perEvidenceCodes {
		// 计数必须为正，否则该状态没有被真实请求触发过。
		if ev.Counts[path][code] < 1 {
			t.Errorf("0023 回执 %s 没有状态 %s 的计数", path, code)
		}
		perEvidenceSeen(t, ev, perEvidenceSpot{path, code})
	}
}

// perEvidenceSeen 核对一条见证：固定六项，且运行与测试都真实存在。
func perEvidenceSeen(t *testing.T, ev perEvidence, s perEvidenceSpot) {
	t.Helper()
	// 见证缺失或不足六项都不能指向一次真实响应。
	w := ev.Witness[s.path][s.code]
	if len(w) != 6 {
		t.Errorf("0023 回执 %s 状态 %s 缺少见证", s.path, s.code)
		return
	}
	s.items(t, ev.Runs, w)
}

// items 核对见证各项：运行与测试存在于运行清单，请求与响应各有一组长度和摘要。
func (s perEvidenceSpot) items(t *testing.T, runs map[string]perRun, w []any) {
	t.Helper()
	run, name := perEvidenceText(w[0]), perEvidenceText(w[1])
	// 运行与测试名必须能在运行清单里找到，且该测试确实发出过请求，见证才指向一次真实执行。
	tests, ok := runs[run]
	if !ok {
		t.Errorf("0023 回执 %s 状态 %s 的见证引用了不存在的运行 %q", s.path, s.code, run)
		return
	}
	if tests.Tests[name] < 1 || !strings.HasPrefix(name, "Test") {
		t.Errorf("0023 回执 %s 状态 %s 的见证引用了运行 %q 中未发出请求的测试 %q", s.path, s.code, run, name)
	}
	// 前两项之后依次是请求长度、请求摘要、响应长度、响应摘要。
	s.digest(t, "请求", w[2], w[3])
	s.digest(t, "响应", w[4], w[5])
}

// digest 核对一组长度与摘要：长度是非负整数，摘要是 64 位十六进制，且空内容只能对应空摘要。
func (s perEvidenceSpot) digest(t *testing.T, side string, size, sum any) {
	t.Helper()
	n, isNum := size.(float64)
	text, isText := sum.(string)
	// JSON 数字解析为浮点数，必须是非负整数；摘要必须是 64 位小写十六进制。
	if !isNum || !isText || n != math.Trunc(n) || n < 0 || !perEvidenceHex.MatchString(text) {
		t.Errorf("0023 回执 %s 状态 %s 的%s长度或摘要格式无效", s.path, s.code, side)
		return
	}
	// 长度为零只能是空内容，其摘要必须是空内容的 SHA-256；长度非零则不得再是空摘要。
	if (n == 0) != (text == perRoutesEmptySHA) {
		t.Errorf("0023 回执 %s 状态 %s 的%s长度 %d 与摘要不一致", s.path, s.code, side, int64(n))
	}
}

// perEvidenceText 取出见证中的字符串项，类型不符时返回空串。
func perEvidenceText(item any) string {
	text, _ := item.(string)
	return text
}

// perEvidenceClosed 核对回执某一段的键恰好是契约里的路径：多出的路径说明有入口没有进入交接。
func perEvidenceClosed[V any](t *testing.T, part string, got map[string]V, want []perRouteRow) {
	t.Helper()
	known := perRoutesIndex(want)
	// 只报告契约之外的键；缺项已由逐条路径的核对覆盖。
	for path := range got {
		if _, ok := known[path]; !ok {
			t.Errorf("0023 回执的%s含契约之外的路径 %s", part, path)
		}
	}
}
