// 通过真实 HTTP 路由验证人员能力入口的会话、身份覆盖和装配边界。
package server_test

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// TestPERAccessContractRequiresSession 验证未登录请求不能读取人员能力。
func TestPERAccessContractRequiresSession(t *testing.T) {
	f := bookFixture(t)
	perContractCall(t, f, perCapabilitiesPath, http.StatusUnauthorized)
}

// TestPERAccessContractAdminNeedsBusinessGrant 验证合法选账管理资格本身不附带业务授权。
func TestPERAccessContractAdminNeedsBusinessGrant(t *testing.T) {
	f := templateFixture(t)
	books := f.call(t, "books", nil, http.StatusOK)
	// 先确认当前会话确有合法选账，再证明其没有任何业务范围。
	if books["selectedId"] == nil || books["selectedId"] == "" {
		t.Fatal("测试管理员未取得合法选账上下文")
	}
	checkNoBusinessScope(t, f)
	perContractCall(t, f, perCapabilitiesPath, http.StatusForbidden)
}

// TestPERAccessContractRejectsSessionOverrides 验证所有身份及账套覆盖查询键均被拒绝。
func TestPERAccessContractRejectsSessionOverrides(t *testing.T) {
	f := templateFixture(t)
	queries := map[string]string{
		"tenantId": "2", "bookId": "2", "memberId": "2", "self": "true",
		"personKey": "other-person", "userId": "2", "personId": "2", "enterpriseId": "2",
	}
	// 每个覆盖键独立发请求，避免一个合法键掩盖另一个伪造键。
	for key, value := range queries {
		t.Run(key, func(t *testing.T) {
			path := perCapabilitiesPath + "?" + key + "=" + value
			perContractCall(t, f, path, http.StatusBadRequest)
		})
	}
}

// TestPERAccessContractOnlyBooksMode 验证目录模式和旧版均不注册人员能力路由。
func TestPERAccessContractOnlyBooksMode(t *testing.T) {
	t.Run("目录模式", func(t *testing.T) {
		perContractNoRoute(t, workspaceFixture(t))
	})
	t.Run("旧版", func(t *testing.T) {
		perContractNoRoute(t, start(t))
	})
}

// perContractNoRoute 登录后直接检查原始状态，避免依赖无路由响应的解码格式。
func perContractNoRoute(t *testing.T, f *fixture) {
	t.Helper()
	f.token = f.call(t, "login", f.login, http.StatusOK)["access_token"].(string)
	perContractStatus(t, f, perCapabilitiesPath, http.StatusNotFound)
}

// perContractCall 复用现有真实请求夹具，并检查响应是否含敏感内容。
func perContractCall(t *testing.T, f *fixture, path string, want int) {
	t.Helper()
	got := f.call(t, path, nil, want)
	raw, err := json.Marshal(got)
	ensure(t, err)
	perContractSafeBody(t, string(raw))
}

// perContractStatus 发送无请求体的 GET，只对状态码和原始响应做断言。
func perContractStatus(t *testing.T, f *fixture, path string, want int) {
	t.Helper()
	req := httptest.NewRequest(http.MethodGet, "/admin/v1/"+path, nil)
	req.Header.Set("Authorization", "Bearer "+f.token)
	out := httptest.NewRecorder()
	f.http.ServeHTTP(out, req)
	if out.Code != want {
		t.Fatalf("%s 期望状态 %d，实际 %d", path, want, out.Code)
	}
	perContractSafeBody(t, out.Body.String())
}

// perContractSafeBody 拒绝错误响应回显薪酬、证件、附件或会话秘密。
func perContractSafeBody(t *testing.T, raw string) {
	t.Helper()
	body := strings.ToLower(raw)
	// 同时覆盖字段名及其序列化内容中的敏感标记。
	for _, marker := range []string{"salary", "wage", "idcard", "idnumber", "attachment", "password", "secret", "access_token", "refresh_token"} {
		if strings.Contains(body, marker) {
			t.Fatalf("响应包含敏感标记 %s", marker)
		}
	}
}
