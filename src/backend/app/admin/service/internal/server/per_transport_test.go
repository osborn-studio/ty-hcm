// 通过回环 HTTP 与隔离数据库核对真实响应、撤权和错误处理。
package server_test

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	// 复用测试夹具的资源清理和隔离绑定。
	"go-wind-admin/app/admin/service/internal/cleanup"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmpersonbinding"
	"go-wind-admin/pkg/entgo/viewer"
)

// perNetwork 发起 TCP 请求，确保敏感部分既不回显也不允许缓存。
func perNetwork(t *testing.T, f *fixture, body string, want int) object {
	t.Helper()
	srv := httptest.NewServer(f.http)
	defer srv.Close()
	req, err := http.NewRequestWithContext(t.Context(), "GET", srv.URL+"/admin/v1/"+perCapabilitiesPath, bytes.NewBufferString(body))
	ensure(t, err)
	req.Header.Set("Authorization", "Bearer "+f.token)
	resp, err := srv.Client().Do(req)
	ensure(t, err)
	defer cleanup.Finish(resp.Body.Close)
	raw, err := io.ReadAll(resp.Body)
	ensure(t, err)
	// 同时验证传输层状态和缓存策略。
	if resp.StatusCode != want || resp.Header.Get("Cache-Control") != "no-store" {
		t.Fatalf("期望 %d 和禁缓存，实际状态 %d", want, resp.StatusCode)
	}
	perContractSafeBody(t, string(raw))
	var data object
	ensure(t, json.Unmarshal(raw, &data))
	return data
}

// TestPERAccessNetwork 身份伪造不能走 GET 正文，解除自然人绑定后不得回读。
func TestPERAccessNetwork(t *testing.T) {
	f := perFixture(t)
	id, login := bindEditor(t, f)
	perDirect(t, f, id, "roster")
	a := perLoginHTTP(t, f, login)
	checkPERProjection(t, perNetwork(t, a, "", 200), "roster")
	perNetwork(t, a, `{"tenantId":9,"bookId":9,"memberId":9}`, 400)
	// 仅在隔离库终止该自然人绑定，保留会话和直授记录。
	ctx := viewer.NewSystemViewerContext(t.Context())
	n, err := f.db.Client.HcmPersonBinding.Update().Where(hcmpersonbinding.UserID(int64(id.(float64))), hcmpersonbinding.EndedAtIsNil()).SetEndedAt(time.Now()).Save(ctx)
	ensure(t, err)
	// 确保解绑只作用于目标自然人。
	if n != 1 {
		t.Fatalf("应解除一个绑定，实际 %d", n)
	}
	// 通过同一旧令牌复验身份失效。
	if got := perNetwork(t, a, "", 401); got["reason"] != "SESSION_INVALID" {
		t.Fatal("解绑后原会话应失效")
	}
}

// TestPERAccessDependency 中断核准目录读取，旧授权结果不可用。
func TestPERAccessDependency(t *testing.T) {
	f := perFixture(t)
	id, login := bindEditor(t, f)
	perDirect(t, f, id, "entry")
	a := perLoginHTTP(t, f, login)
	checkPERProjection(t, perNetwork(t, a, "", 200), "entry")
	// 目录不可读是依赖故障，不能误报为已撤权或仍然有效。
	t.Setenv("PLAT_SCOPE_CATALOG_FILE", t.TempDir())
	perNetwork(t, a, "", 503)
}

// perLoginHTTP 在随机回环端口实际登录，不复制管理员的会话。
func perLoginHTTP(t *testing.T, f *fixture, login object) *fixture {
	t.Helper()
	srv := httptest.NewServer(f.http)
	defer srv.Close()
	body, err := json.Marshal(login)
	ensure(t, err)
	resp, err := srv.Client().Post(srv.URL+"/admin/v1/login", "application/json", bytes.NewReader(body))
	ensure(t, err)
	defer cleanup.Finish(resp.Body.Close)
	// 仅从登录响应读取业务会话。
	var tokens object
	ensure(t, json.NewDecoder(resp.Body).Decode(&tokens))
	a := *f
	a.login = login
	a.token, _ = tokens["access_token"].(string)
	// 拒绝将管理员令牌误作普通成员。
	if resp.StatusCode != http.StatusOK || a.token == "" || a.token == f.token {
		t.Fatal("未取得独立业务会话")
	}
	return &a
}
