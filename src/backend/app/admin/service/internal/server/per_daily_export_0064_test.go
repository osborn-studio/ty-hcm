// 正式花名册下载复核原批受理和同一组展示字段。
package server_test

import (
	"crypto/rand"
	"github.com/stretchr/testify/require"
	"net/http/httptest"
	"testing"
)

// TestPER0064FormalDownload 从真实启用员工生成文件，取得下载授权前不可取走。
func TestPER0064FormalDownload(t *testing.T) {
	verifyDailyFile64(t, []string{"staffNo", "name"}, []string{"0008", "合成上级"})
}

// TestPER0064FormalPhone 领取时仍须具备独立下载权及手机号原文授权。
func TestPER0064FormalPhone(t *testing.T) {
	verifyDailyFile64(t, []string{"name", "phone"}, []string{"合成上级", "13800000001"})
}

// verifyDailyFile64 真正签发并复读同一份文件。
func verifyDailyFile64(t *testing.T, fields, want []string) {
	t.Helper()
	x := startFormalWith0037(t, formalOptions0037{Extend: dailyCatalog61})
	x.dailyFile64(t, fields, want)
}

// dailyFile64 核对正式启用后获准下载的原文件。
func (x *formal0037) dailyFile64(t *testing.T, fields, want []string) {
	t.Helper()
	openFirst60(t, x)
	id := x.maker.User.UserID
	perDirect(t, x.fixture, id, "handle")
	perDirect(t, x.fixture, id, "export")
	page := checkDaily61(t, x, "ACTIVE", 1)
	srv := httptest.NewServer(x.reader.http)
	defer srv.Close()
	q := object{"day": x.day, "tab": "ACTIVE", "snapshot": page["snapshot"], "requestId": rand.Text(), "fields": fields}
	accepted := requireExportAccepted(t, exportPost(srv, x.reader.token, dailyPath61+"export", q), object{"requestId": q["requestId"], "kind": "EXPORT"})
	out := requireExportCompleted(t, srv, x.reader.token, accepted)
	require.Equal(t, float64(1), out["rows"])
	// 重新授权只能下载已生成的原册。
	denied := exportPost(srv, x.reader.token, rosterExportDownloadPath, rosterExportDownloadBody(out))
	rosterExportStatus(t, denied, 403, "缺少下载权")
	perDirect(t, x.fixture, id, "export_download")
	file := rosterExportDownload(t, srv, x.reader.token, out)
	sheets := rosterExportSheets(t, file)
	require.Equal(t, want, sheets[0].Rows[1])
}
