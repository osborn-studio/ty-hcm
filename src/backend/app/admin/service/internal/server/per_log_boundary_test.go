// 人事请求在解析正文和进入业务方法前也可能失败，最外层须统一收口。
package server

import (
	"bytes"
	"encoding/json"
	"log"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
)

// TestPER0002TransportPanic 中间件故障不能传播到默认堆栈打印器。
func TestPER0002TransportPanic(t *testing.T) {
	const payload = "synthetic-panic-body"
	req := httptest.NewRequest(http.MethodGet, "/admin/v1/enterprise-personnel/capabilities", nil)
	// 测试只报告固定原因，避免测试工具将崩溃原值带出。
	defer func() {
		if recover() != nil {
			t.Fatal("人员入口未隔离中间件崩溃")
		}
	}()
	next := http.HandlerFunc(func(http.ResponseWriter, *http.Request) { panic(payload) })
	checkTransportLog(t, req, next, http.StatusInternalServerError)
}

// TestPER0002OversizeLog 上传超限在调用服务前就应产生安全的拒绝记录。
func TestPER0002OversizeLog(t *testing.T) {
	req := httptest.NewRequest(http.MethodPost, "/admin/v1/enterprise-personnel/drafts/upload", nil)
	req.ContentLength = 1 << 32
	// 超限请求不得进入文件处理。
	next := http.HandlerFunc(func(http.ResponseWriter, *http.Request) { t.Fatal("超限请求进入下游") })
	checkTransportLog(t, req, next, http.StatusRequestEntityTooLarge)
}

// checkTransportLog 复用实际限流过滤器，既验响应又验失败记录。
func checkTransportLog(t *testing.T, r *http.Request, next http.Handler, want int) {
	t.Helper()
	var logs bytes.Buffer
	old := log.Writer()
	log.SetOutput(&logs)
	defer log.SetOutput(old)
	// 请求头内的跟踪号与崩溃原值均不可信。
	r.Header.Set("X-Trace-Id", "synthetic-untrusted-id")
	res := httptest.NewRecorder()
	limit(next).ServeHTTP(res, r)
	if res.Code != want || strings.Contains(res.Body.String()+logs.String(), "synthetic-") {
		t.Fatal("错误响应状态不匹配或含未受控信息")
	}
	// 验证异常没有被当成成功。
	checkTransportPair(t, logs.String(), want)
}

// checkTransportPair 同一追踪号下，首行与异常必须可定位。
func checkTransportPair(t *testing.T, raw string, want int) {
	t.Helper()
	var start, end map[string]any
	dec := json.NewDecoder(strings.NewReader(raw))
	if dec.Decode(&start) != nil || dec.Decode(&end) != nil || dec.More() {
		t.Fatal("传输错误未产生一对结构化记录")
	}
	// 只容许本次请求的追踪号，拒绝未分类异常。
	id, _ := start["traceId"].(string)
	if len(id) < 20 || end["traceId"] != id || start["level"] != "info" || start["result"] != "START" {
		t.Fatal("传输记录未关联")
	}
	stack, _ := end["stack"].([]any)
	if end["level"] != "error" || end["result"] != strconv.Itoa(want) || len(stack) == 0 || end["reason"] == nil {
		t.Fatal("传输错误未记录结果码、分类和安全位置")
	}
}
