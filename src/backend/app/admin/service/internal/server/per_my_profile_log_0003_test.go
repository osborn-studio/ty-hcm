// 本人资料的访问日志只有动作和结果，地址参数、姓名和工号都不能进入日志。
package server

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

// profilePath0003 本人资料的固定地址。
const profilePath0003 = "/admin/v1/hcm/my-profile"

// serveProfile0003 走真实的人事日志外层，业务应答由用例给出。
func serveProfile0003(status int, body string) {
	r := httptest.NewRequest(http.MethodGet, profilePath0003+"?staffNo=synthetic-number", nil)
	servePersonnelHTTP(httptest.NewRecorder(), r, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(status)
		_, _ = w.Write([]byte(body))
	}))
}

// TestPERSelf0003LogSuccess 读取成功时只有开始和结束两行，不含返回内容。
func TestPERSelf0003LogSuccess(t *testing.T) {
	r := httptest.NewRequest(http.MethodGet, profilePath0003, nil)
	require.True(t, isPersonnelHTTP(r))
	require.Equal(t, "ReadMyProfile", personnelAction(r))
	buf := capturePersonnelLog(t)
	serveProfile0003(http.StatusOK, `{"linked":true,"name":"synthetic-name","jobs":[{"staffNo":"synthetic-number"}]}`)
	raw := buf.String()
	require.NotContains(t, raw, "synthetic-")
	lines := strings.Split(strings.TrimSpace(raw), "\n")
	require.Len(t, lines, 2)
	// 两行都是同一个登记动作，结束行记下真实状态。
	for n, result := range []string{"START", "200"} {
		var event map[string]any
		require.NoError(t, json.Unmarshal([]byte(lines[n]), &event))
		require.Equal(t, "ReadMyProfile", event["action"])
		require.Equal(t, result, event["result"])
	}
}

// TestPERSelf0003LogRefused 专用账号被拒绝和服务故障分别留痕，同样不带原值。
func TestPERSelf0003LogRefused(t *testing.T) {
	buf := capturePersonnelLog(t)
	serveProfile0003(http.StatusForbidden, `{"code":403,"reason":"PER_FORBIDDEN","message":"synthetic-name"}`)
	checkFinalEvent(t, buf, 403, "REFUSED")
	buf.Reset()
	serveProfile0003(http.StatusServiceUnavailable, `{"code":503,"reason":"PER_UNAVAILABLE","message":"synthetic-name"}`)
	checkFinalEvent(t, buf, 503, "FAILED")
}
