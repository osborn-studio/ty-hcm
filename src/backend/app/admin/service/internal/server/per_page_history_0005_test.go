// 导出记录以受理时的账号、成员和自然人绑定为准。
package server_test

import (
	"crypto/rand"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/require"
)

// TestPERPage0005Export 重新登录可下载自己的原批，其他登录人没有该行。
func TestPERPage0005Export(t *testing.T) {
	x := startFormalWith0037(t, formalOptions0037{Extend: dailyCatalog61})
	openFirst60(t, x)
	for _, k := range []string{"handle", "export", "export_download"} {
		perDirect(t, x.fixture, x.maker.User.UserID, k)
	}
	p := checkDaily61(t, x, "ACTIVE", 1)
	srv := httptest.NewServer(x.reader.http)
	defer srv.Close()
	q := object{"tab": "ACTIVE", "day": x.day, "requestId": rand.Text(), "snapshot": p["snapshot"], "fields": []string{"name"}}
	// 先走完整异步签发，确保重登拿到成品定位。
	accepted := requireExportAccepted(t, exportPost(srv, x.reader.token, dailyPath61+"export", q), object{"requestId": q["requestId"], "kind": "EXPORT"})
	out := requireExportCompleted(t, srv, x.reader.token, accepted)
	other := x.checker.call(t, rosterExportProgressPath, object{"history": true}, 200)
	require.Empty(t, other["items"])
	checkHistory5(t, x, srv, out)
}

// checkHistory5 用新会话直接从历史行下载，不能依赖浏览器本地缓存。
func checkHistory5(t *testing.T, x *formal0037, srv *httptest.Server, out object) {
	t.Helper()
	fresh := *x.reader
	fresh.token = ""
	fresh.token = fresh.call(t, "login", fresh.login, 200)["access_token"].(string)
	page := fresh.call(t, rosterExportProgressPath, object{"history": true}, 200)
	require.Equal(t, x.book.TimeZone, page["timeZone"])
	require.Len(t, page["items"], 1)
	// 重新登录不重新签发文件，必须复用原批摘要和版本。
	row := page["items"].([]any)[0].(object)
	for _, k := range []string{"requestId", "batchId", "state", "version", "digest", "expiresAt", "rows"} {
		require.Equal(t, out[k], row[k], k)
	}
	require.NotEmpty(t, row["createdAt"])
	require.Equal(t, "ACTIVE", row["tab"])
	require.Equal(t, float64(1), row["rows"])
	require.NotEmpty(t, rosterExportDownload(t, srv, fresh.token, row))
}
