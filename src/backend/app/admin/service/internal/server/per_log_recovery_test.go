// 用真实 Kratos 装配和受控故障覆盖中间件恢复、超时、路径拒绝及下载中断。
package server

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"log"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"

	admin "go-wind-admin/api/gen/go/admin/service/v1"
	api "go-wind-admin/api/gen/go/hcm/service/v1"
	"go-wind-admin/app/admin/service/internal/service"
)

// panicRPC 只重写能力查询，其余生成方法不在本例触发。
type panicRPC struct {
	admin.EnterprisePersonnelHTTPServer // 生成接口的其余入口
}

// PersonnelCapabilities 在进入真实恢复中间件后触发受控故障。
func (panicRPC) PersonnelCapabilities(context.Context, *api.Empty) (*api.PersonnelCapabilitiesReply, error) {
	panic("synthetic-untrusted-panic")
}

// TestPER0002KratosRecovery 实际装配层必须阻止默认恢复器拿到原始异常值。
func TestPER0002KratosRecovery(t *testing.T) {
	srv := NewHTTP(&service.Platform{})
	admin.RegisterEnterprisePersonnelHTTPServer(srv, panicRPC{})
	r := httptest.NewRequest(http.MethodGet, perHTTPPrefix+"capabilities", nil)
	w := httptest.NewRecorder()
	buf := capturePersonnelLog(t)
	srv.ServeHTTP(w, r)
	// 禁止用 Kratos 的默认未知错误替代原受控恢复。
	if w.Code != 500 || !strings.Contains(w.Body.String(), "PER_UNAVAILABLE") || strings.Contains(w.Body.String(), "synthetic-") {
		t.Fatal("实际服务未进入受控恢复层")
	}
	checkFinalEvent(t, buf, 500, "PANIC")
}

// TestPER0002HTTPTimeout 已超时的依赖仍保持对外 503，日志需区分超时。
func TestPER0002HTTPTimeout(t *testing.T) {
	ctx, cancel := context.WithDeadline(t.Context(), time.Now().Add(-time.Second))
	defer cancel()
	r := httptest.NewRequestWithContext(ctx, http.MethodGet, perHTTPPrefix+"capabilities", nil)
	buf := capturePersonnelLog(t)
	// 返回和人员服务相同的故障码。
	limit(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(503) })).ServeHTTP(httptest.NewRecorder(), r)
	checkFinalEvent(t, buf, 503, "TIMEOUT")
}

// TestPER0002DirectoryReject 非规范人事路径在独立目录中仍须留痕，不能开放下游。
func TestPER0002DirectoryReject(t *testing.T) {
	r := httptest.NewRequest(http.MethodGet, perHTTPPrefix+"../synthetic-path", nil)
	w := httptest.NewRecorder()
	buf := capturePersonnelLog(t)
	directoryOnly(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { t.Fatal("目录异常路径已放行") })).ServeHTTP(w, r)
	// 不改变目录的原拒绝语义。
	if w.Code != 404 || !strings.Contains(w.Body.String(), "NOT_AVAILABLE") {
		t.Fatal("目录路径拒绝发生改变")
	}
	checkFinalEvent(t, buf, 404, "REFUSED")
}

// downloadFailure 模拟已经刷新响应头，随后写入时用户断开连接。
type downloadFailure struct {
	*httptest.ResponseRecorder // 记录实际发出的响应头
}

// Write 返回不可用于运维日志的外部错误。
func (downloadFailure) Write([]byte) (int, error) { return 0, errors.New("synthetic-download") }

// TestPER0002DownloadFailure 回读 Flush 和 Write 的真实结果，禁止用 200 标为成功。
func TestPER0002DownloadFailure(t *testing.T) {
	r := httptest.NewRequest(http.MethodGet, perHTTPPrefix+"exports/download", nil)
	w := downloadFailure{httptest.NewRecorder()}
	buf := capturePersonnelLog(t)
	// 先刷新再注入故障，不能因为日志改变对外状态。
	limit(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.(http.Flusher).Flush()
		if _, err := w.Write([]byte("synthetic-data")); err == nil {
			t.Fatal("测试未触发写入错误")
		}
	})).ServeHTTP(w, r)
	if w.Code != 200 || !w.Flushed {
		t.Fatal("响应未实际刷新")
	}
	checkFinalEvent(t, buf, 200, "FAILED")
}

// capturePersonnelLog 用例退出时还原标准采集器。
func capturePersonnelLog(t *testing.T) *bytes.Buffer {
	t.Helper()
	old := log.Writer()
	buf := new(bytes.Buffer)
	log.SetOutput(buf)
	t.Cleanup(func() { log.SetOutput(old) })
	return buf
}

// checkFinalEvent 必须有首末两行、同号、无原值，且拒绝或故障均经安全位置栈定位。
func checkFinalEvent(t *testing.T, buf *bytes.Buffer, status int, reason string) {
	t.Helper()
	var a, b map[string]any
	d := json.NewDecoder(buf)
	if strings.Contains(buf.String(), "synthetic-") || d.Decode(&a) != nil || d.Decode(&b) != nil || d.More() {
		t.Fatal("日志原值泄露或事件不完整")
	}
	// 核对结果与错误类型，不能因已发成功头漏报异常。
	stack, _ := b["stack"].([]any)
	if a["result"] != "START" || a["traceId"] != b["traceId"] || len(stack) == 0 || b["level"] != "error" {
		t.Fatal("异常未关联或丢失安全位置")
	}
	if b["result"] != strconv.Itoa(status) || b["reason"] != reason {
		t.Fatal("异常结果或原因错误")
	}
}
