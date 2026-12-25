// 即使出口不可用，也不能无记录地执行人事写入，或将故障内容交给其他日志。
package server

import (
	"bytes"
	"encoding/json"
	"errors"
	"log"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// perFailedCollector 模拟只在写入时返回内部故障的采集器。
type perFailedCollector struct{}

// Write 禁止记录异常原值或将其传给客户端。
func (perFailedCollector) Write([]byte) (int, error) {
	return 0, errors.New("synthetic-collector-secret")
}

// TestPER0002FailClosed 入口首行不可用时，实际下游调用次数必须为零。
func TestPER0002FailClosed(t *testing.T) {
	old := log.Writer()
	log.SetOutput(perFailedCollector{})
	defer log.SetOutput(old)
	// 请求正文甚至不应送入处理器。
	req := httptest.NewRequest("POST", perHTTPPrefix+"roster/note", strings.NewReader("synthetic-body"))
	out := httptest.NewRecorder()
	limit(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { t.Fatal("未记录入口就放行") })).ServeHTTP(out, req)
	if out.Code != 503 || out.Header().Get("Cache-Control") != "no-store" || strings.Contains(out.Body.String(), "synthetic-") {
		t.Fatal("采集失败返回不安全")
	}
}

// TestPER0002PanicClass 崩溃与普通依赖异常要可区分，不能因已有部分响应漏记错误。
func TestPER0002PanicClass(t *testing.T) {
	var buf bytes.Buffer
	old := log.Writer()
	log.SetOutput(&buf)
	defer log.SetOutput(old)
	// 模拟处理器发出响应头后才异常，不允许重发响应。
	req := httptest.NewRequest("GET", perHTTPPrefix+"capabilities", nil)
	out := httptest.NewRecorder()
	limit(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
		panic("synthetic-after-headers")
	})).ServeHTTP(out, req)
	// 核对已发状态及受控崩溃分类。
	var record map[string]any
	lines := strings.Split(strings.TrimSpace(buf.String()), "\n")
	if out.Code != 200 || strings.Contains(buf.String(), "synthetic-") || json.Unmarshal([]byte(lines[len(lines)-1]), &record) != nil {
		t.Fatal("发送响应后异常未安全收口")
	}
	if record["reason"] != "PANIC" || record["level"] != "error" || record["result"] != "200" {
		t.Fatal("响应后崩溃丢失分类或改写已发状态")
	}
}
