// 本人资料的真实 HTTP 入口：只认会话，任何指定他人的参数都按参数错误拒绝。
package server_test

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

// profileBody0003 发送带正文的读取请求，返回状态码。
func profileBody0003(f *fixture, body string) int {
	r := httptest.NewRequest(http.MethodGet, "/admin/v1/hcm/my-profile", strings.NewReader(body))
	r.Header.Set("Content-Type", "application/json")
	r.Header.Set("Authorization", "Bearer "+f.token)
	out := httptest.NewRecorder()
	f.http.ServeHTTP(out, r)
	return out.Code
}

// TestPERSelf0003HTTP 普通会话可读，多传编号、工号、姓名或公司一律 400，未登录 401。
func TestPERSelf0003HTTP(t *testing.T) {
	f, _ := entryAccount24(t, false)
	const path = "hcm/my-profile"
	require.Equal(t, false, f.call(t, path, nil, 200)["linked"])
	// 参数放在地址或正文里都不能生效。
	for _, extra := range []string{"?userId=1", "?personId=1", "?staffNo=NO1", "?name=synthetic", "?companyId=1"} {
		f.call(t, path+extra, nil, 400)
	}
	require.Equal(t, 400, profileBody0003(f, `{"userId":1}`))
	require.Contains(t, pageRoutes1(entryRoot(t, f, "3")), "MyProfile")
	f.token = ""
	f.call(t, path, nil, 401)
}

// TestPERSelf0003HTTPEntry 待入职的专用账号读取被拒绝，菜单也只有我的入职。
func TestPERSelf0003HTTPEntry(t *testing.T) {
	f, _ := entryAccount24(t, true)
	f.call(t, "hcm/my-profile", nil, 403)
	require.Equal(t, map[string]string{"MyEntry": "EntryHome"}, pageRoutes1(entryRoot(t, f, "3")))
}

// TestPERSelf0003Landing 没有任何账套的普通员工登录后直接到我的资料，能选账的人仍先选账。
func TestPERSelf0003Landing(t *testing.T) {
	f := approvedEnterprise(t)
	_, login := bindEditor(t, f)
	staff := perLoginHTTP(t, f, login)
	require.Empty(t, staff.call(t, "books", nil, 200)["items"])
	require.Equal(t, "/app/my-profile", staff.call(t, "me", nil, 200)["homePath"])
	require.Contains(t, pageRoutes1(entryRoot(t, staff, "3")), "MyProfile")
	// 只有落点不同，业务页面仍需先有账套。
	require.Equal(t, "/app/books", entryRoot(t, staff, "3")["redirect"])
	admin := perLoginHTTP(t, f, f.login)
	require.NotEqual(t, "/app/my-profile", admin.call(t, "me", nil, 200)["homePath"])
}
