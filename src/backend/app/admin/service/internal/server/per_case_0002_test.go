// 本文件用合成标记验证人事 HTTP 运行日志的结构、追踪和拒漏边界。
package server_test

import (
	"bytes"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"log"
	// 回环请求与日志字段验证。
	"net/http"
	"net/http/httptest"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"
)

// 每类输入使用不同的合成标记，禁止失败信息回显这些原值。
const (
	per0002PathMarker       = "PER0002/path?9fX=<alpha>&"
	per0002QueryMarker      = "PER0002 query=9fX/<alpha>&"
	per0002CredentialMarker = "PER0002-CREDENTIAL-9fX/<alpha>&"
	per0002BodyMarker       = "PER0002-body-9fX-<alpha>&\"quote\""
)

// 日志各安全字段采用保守语法，位置只允许相对 Go 文件及行号。
var (
	per0002TracePattern    = regexp.MustCompile(`^[A-Za-z0-9_-]{22,128}$`)
	per0002FieldPattern    = regexp.MustCompile(`^[a-z][A-Za-z0-9]{0,63}$`)
	per0002ReasonPattern   = regexp.MustCompile(`^[A-Z][A-Z0-9_]{0,63}$`)
	per0002LocationPattern = regexp.MustCompile(`^[A-Za-z0-9_./-]+\.go:[1-9][0-9]*$`)
)

// per0002Case 描述一次真实 HTTP 探测及其预期状态。
type per0002Case struct {
	name       string // 不携带输入原值的子测试名
	target     string // 回环处理器的请求目标
	body       string // 合成请求正文
	credential string // 合成或隔离会话凭据
	want       int    // 预期 HTTP 状态
}

// TestPER0002StrictSafeLogs 覆盖成功和拒绝入口的严格 JSON、同号追踪及编码零命中。
func TestPER0002StrictSafeLogs(t *testing.T) {
	f := perFixture(t)
	id, login := bindEditor(t, f)
	perDirect(t, f, id, "roster")
	client := perLoginHTTP(t, f, login)
	body, err := json.Marshal(object{"note": per0002BodyMarker})
	ensure(t, err)
	target := "/admin/v1/" + perCapabilitiesPath
	seen := make(map[string]struct{})
	success := per0002Case{name: "success", target: target, credential: client.token, want: http.StatusOK}
	per0002Unique(t, seen, per0002Verify(t, client.http, success))
	cases := per0002Cases(target, string(body), client.token)
	// 每种拒绝都重新经过真实路由，不能复用成功追踪号。
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			per0002Unique(t, seen, per0002Verify(t, client.http, tc))
		})
	}
}

// per0002Cases 构造路径、查询、正文和凭据四类拒绝探测。
func per0002Cases(target, body, token string) []per0002Case {
	root := "/admin/v1/enterprise-personnel/"
	return []per0002Case{
		{name: "path", target: root + url.PathEscape(per0002PathMarker), credential: token, want: http.StatusNotFound},
		{name: "query", target: target + "?tenantId=" + url.QueryEscape(per0002QueryMarker), credential: token, want: http.StatusBadRequest},
		{name: "body", target: target, body: body, credential: token, want: http.StatusBadRequest},
		{name: "credential", target: target, credential: per0002CredentialMarker, want: http.StatusUnauthorized},
	}
}

// per0002Verify 检查状态、全部日志及拒绝响应中的已有追踪号。
func per0002Verify(t *testing.T, handler http.Handler, tc per0002Case) string {
	t.Helper()
	status, body, raw := per0002Send(handler, tc)
	if status != tc.want {
		t.Fatal("HTTP 探测状态不符合预期")
	}
	per0002NoLeak(t, raw, tc.credential)
	entries := per0002Entries(t, raw, status)
	trace := per0002Sequence(t, entries, status)
	// 只有响应已经发布追踪号时才做一致性比较。
	if got, ok := per0002BodyTrace(body); ok && (got == "" || got != trace) {
		t.Fatal("拒绝响应与日志追踪号不一致")
	}
	return trace
}

// per0002Send 截取标准日志并在返回前恢复原 Writer。
func per0002Send(handler http.Handler, tc per0002Case) (int, string, string) {
	previous := log.Writer()
	var captured bytes.Buffer
	log.SetOutput(&captured)
	defer log.SetOutput(previous)
	req := httptest.NewRequest(http.MethodGet, tc.target, strings.NewReader(tc.body))
	req.Header.Set("Content-Type", "application/json")
	// 空凭据表示不发送认证头。
	if tc.credential != "" {
		req.Header.Set("Authorization", "Bearer "+tc.credential)
	}
	out := httptest.NewRecorder()
	handler.ServeHTTP(out, req)
	return out.Code, out.Body.String(), captured.String()
}

// per0002Entries 按物理行解析 JSON，禁止空日志、单行流及首末行缺失。
func per0002Entries(t *testing.T, raw string, status int) []object {
	t.Helper()
	if raw == "" {
		t.Fatal("请求没有产生结构化日志")
	}
	lines := strings.Split(strings.TrimSuffix(raw, "\n"), "\n")
	if len(lines) < 2 {
		t.Fatal("请求缺少入口或结束日志")
	}
	entries := make([]object, len(lines))
	// 每行独立解析，多行堆栈或文本前缀都会被拒绝。
	for i, line := range lines {
		entries[i] = per0002Entry(t, line)
	}
	return entries
}

// per0002Entry 核对单行字段集合、必填项和安全字段内容。
func per0002Entry(t *testing.T, line string) object {
	t.Helper()
	var entry object
	if json.Unmarshal([]byte(line), &entry) != nil {
		t.Fatal("日志行不是严格 JSON 对象")
	}
	per0002AllowedKeys(t, entry)
	per0002CoreFields(t, entry)
	per0002OptionalFields(t, entry)
	return entry
}

// per0002AllowedKeys 只准五个必填键和三个安全可选键。
func per0002AllowedKeys(t *testing.T, entry object) {
	t.Helper()
	allowed := []string{"time", "level", "traceId", "action", "result", "fields", "reason", "stack"}
	for key := range entry {
		if !per0002Contains(allowed, key) {
			t.Fatal("日志包含白名单外字段")
		}
	}
	// 必填键不得省略或置空。
	for _, key := range allowed[:5] {
		if entry[key] == nil {
			t.Fatal("日志缺少必填字段")
		}
	}
}

// per0002Contains 是小规模固定白名单的精确匹配。
func per0002Contains(values []string, want string) bool {
	for _, value := range values {
		if value == want {
			return true
		}
	}
	return false
}

// per0002CoreFields 校验时间、级别、随机号、固定动作及结果码的类型和语法。
func per0002CoreFields(t *testing.T, entry object) {
	t.Helper()
	stamp := per0002String(t, entry, "time")
	if _, err := time.Parse(time.RFC3339Nano, stamp); err != nil {
		t.Fatal("日志时间不是 RFC3339Nano")
	}
	// 异常仅接受固定级别，定位信息不可为空。
	level := per0002String(t, entry, "level")
	if level != "info" && level != "error" {
		t.Fatal("日志级别超出 info/error")
	}
	if !per0002TracePattern.MatchString(per0002String(t, entry, "traceId")) {
		t.Fatal("日志追踪号不符合随机号边界")
	}
	// 入口动作和结果都要可用于定位。
	action := per0002String(t, entry, "action")
	if action == "" || strings.TrimSpace(action) != action {
		t.Fatal("日志动作不是固定非空标识")
	}
	if per0002String(t, entry, "result") == "" {
		t.Fatal("日志结果码为空")
	}
}

// per0002String 读取必填字符串，错误信息不携带字段原值。
func per0002String(t *testing.T, entry object, key string) string {
	t.Helper()
	value, ok := entry[key].(string)
	if !ok {
		t.Fatal("日志必填字段类型错误")
	}
	return value
}

// per0002OptionalFields 限制字段名、分类原因及安全位置数组。
func per0002OptionalFields(t *testing.T, entry object) {
	t.Helper()
	if value, ok := entry["fields"]; ok {
		per0002SafeNames(t, value)
	}
	if value, ok := entry["reason"]; ok {
		reason, valid := value.(string)
		if !valid || !per0002ReasonPattern.MatchString(reason) {
			t.Fatal("日志异常原因不是安全分类")
		}
	}
	if value, ok := entry["stack"]; ok {
		per0002SafeStack(t, value)
	}
	// 异常行必须同时携带分类和非空安全位置栈。
	if entry["level"] == "error" {
		if entry["reason"] == nil || len(per0002Array(t, entry["stack"])) == 0 {
			t.Fatal("异常日志缺少分类或安全位置栈")
		}
	}
}

// per0002SafeNames 只准 lowerCamel 字段名，不准字段值对象。
func per0002SafeNames(t *testing.T, value any) {
	t.Helper()
	for _, item := range per0002Array(t, value) {
		name, ok := item.(string)
		if !ok || !per0002FieldPattern.MatchString(name) {
			t.Fatal("日志 fields 包含非安全字段名")
		}
	}
}

// per0002SafeStack 只准无参数、无绝对路径的 Go 文件行号数组。
func per0002SafeStack(t *testing.T, value any) {
	t.Helper()
	for _, item := range per0002Array(t, value) {
		location, ok := item.(string)
		if !ok || !per0002LocationPattern.MatchString(location) || strings.HasPrefix(location, "/") {
			t.Fatal("日志 stack 包含非安全位置")
		}
	}
}

// per0002Array 读取安全数组，禁止以字符串或自由对象代替。
func per0002Array(t *testing.T, value any) []any {
	t.Helper()
	items, ok := value.([]any)
	if !ok {
		t.Fatal("日志安全字段不是数组")
	}
	return items
}

// per0002Sequence 核对首行 START、末行状态及全链同号同动作。
func per0002Sequence(t *testing.T, entries []object, status int) string {
	t.Helper()
	first := entries[0]
	trace, action := first["traceId"], first["action"]
	if first["level"] != "info" || first["result"] != "START" {
		t.Fatal("首行不是 info START")
	}
	want := strconv.Itoa(status)
	if len(want) != 3 || entries[len(entries)-1]["result"] != want {
		t.Fatal("末行不是 HTTP 三位状态码字符串")
	}
	// 同一请求的所有出口共用入口生成的随机号和固定动作。
	for _, entry := range entries {
		if entry["traceId"] != trace || entry["action"] != action {
			t.Fatal("同一请求的追踪号或动作发生变化")
		}
	}
	return trace.(string)
}

// per0002BodyTrace 读取拒绝体已有 metadata.traceId，并保持缺失与空值的区别。
func per0002BodyTrace(body string) (string, bool) {
	var out object
	if json.Unmarshal([]byte(body), &out) != nil {
		return "", false
	}
	// 普通拒绝可能没有追踪元数据，存在时严格核对。
	metadata, ok := out["metadata"].(object)
	if !ok {
		return "", false
	}
	value, exists := metadata["traceId"]
	if !exists {
		return "", false
	}
	trace, _ := value.(string)
	return trace, true
}

// per0002NoLeak 扫描所有合成输入、实际隔离会话及常见编码变体。
func per0002NoLeak(t *testing.T, raw, credential string) {
	t.Helper()
	markers := []string{per0002PathMarker, per0002QueryMarker, per0002BodyMarker, credential}
	for _, marker := range markers {
		for _, variant := range per0002Variants(marker) {
			if variant != "" && strings.Contains(raw, variant) {
				t.Fatal("日志命中合成输入或其编码变体")
			}
		}
	}
}

// per0002Variants 覆盖原串、URL、Base64 和十六进制表示。
func per0002Variants(marker string) []string {
	data := []byte(marker)
	return []string{
		marker,
		url.QueryEscape(marker),
		url.PathEscape(marker),
		base64.StdEncoding.EncodeToString(data),
		base64.RawStdEncoding.EncodeToString(data),
		base64.URLEncoding.EncodeToString(data),
		base64.RawURLEncoding.EncodeToString(data),
		hex.EncodeToString(data),
		strings.ToUpper(hex.EncodeToString(data)),
	}
}

// per0002Unique 防止不同请求复用固定追踪号。
func per0002Unique(t *testing.T, seen map[string]struct{}, trace string) {
	t.Helper()
	if _, exists := seen[trace]; exists {
		t.Fatal("不同请求复用了追踪号")
	}
	seen[trace] = struct{}{}
}
