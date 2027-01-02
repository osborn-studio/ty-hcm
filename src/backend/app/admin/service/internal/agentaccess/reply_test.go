package agentaccess

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
)

// TestSucceedKeepsZero 总数为 0、后面没有更多时也要写出，否则命令行会当成出错。
func TestSucceedKeepsZero(t *testing.T) {
	w := httptest.NewRecorder()
	none, more := 0, false
	Succeed(w, "ok", []string{}, Meta{RequestID: "req-1", AsOf: "2027-01-01T09:30:00+08:00", Page: 1, PageSize: 20, Total: &none, HasMore: &more})
	want := `{"ok":true,"status":"ok","data":[],"meta":{"requestId":"req-1","asOf":"2027-01-01T09:30:00+08:00","page":1,"pageSize":20,"total":0,"hasMore":false}}`
	// 整句比对，多一项或少一项都失败。
	if w.Code != http.StatusOK || w.Body.String() != want {
		t.Fatalf("返回不对：%d %s", w.Code, w.Body)
	}
	if w.Header().Get("Cache-Control") != "no-store" || w.Header().Get("Content-Type") != "application/json" {
		t.Fatalf("请求头不对：%v", w.Header())
	}
}

// TestFailHidesCause 不认识的错误不能把原因带出去。
func TestFailHidesCause(t *testing.T) {
	w := httptest.NewRecorder()
	Fail(w, errors.New("dial tcp 127.0.0.1:1"), "req-2")
	want := `{"ok":false,"status":"error","error":{"code":"INTERNAL","message":"系统出错","hint":"请把请求编号告诉系统管理员","requestId":"req-2"}}`
	if w.Code != http.StatusInternalServerError || w.Body.String() != want {
		t.Fatalf("返回不对：%d %s", w.Code, w.Body)
	}
	// 请求编号不能留在共用的说明里。
	if ErrInternal.RequestID != "" {
		t.Fatal("共用的说明被改动")
	}
}

// TestFailHeaders 没登录和太频繁各有规定的请求头。
func TestFailHeaders(t *testing.T) {
	w := httptest.NewRecorder()
	Fail(w, ErrToken, "req-3")
	if w.Code != http.StatusUnauthorized || w.Header().Get("WWW-Authenticate") != "Bearer" {
		t.Fatalf("没登录的返回不对：%d %v", w.Code, w.Header())
	}
	// 没有写秒数时至少等一秒。
	w = httptest.NewRecorder()
	Fail(w, &Fault{Status: http.StatusTooManyRequests, Code: "RATE_LIMITED", Message: "太频繁了"}, "req-4")
	if w.Code != http.StatusTooManyRequests || w.Header().Get("Retry-After") != "1" {
		t.Fatalf("太频繁的返回不对：%d %v", w.Code, w.Header())
	}
}
