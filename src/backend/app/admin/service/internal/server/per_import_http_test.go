// 经真实回环服务器收发两种原件和错误工作簿。
package server_test

import (
	"encoding/base64"
	"go-wind-admin/app/admin/service/internal/perfile"
	"go-wind-admin/pkg/entgo/viewer"
	"net/http/httptest"
	"strings"
	"testing"
)

// TestPERImportCheckHTTP 验证实际网络连接、权限隔离和普通消息上限。
func TestPERImportCheckHTTP(t *testing.T) {
	t.Setenv("PLAT_PER_MATERIAL_DIR", t.TempDir())
	f := importSession(t)
	srv := httptest.NewServer(f.http)
	defer srv.Close()
	q := importSample()
	q["source"] = strings.Repeat("x", 65536)
	if code, _ := personnelPost(srv, f.token, importPath+"upload", q); code != 400 && code != 413 {
		t.Fatal("消息超限", code)
	}
	// 两种真实类型分别包含一行科学计数法编号。
	raw, err := perfile.Workbook([]perfile.Sheet{{Name: "人员", Rows: [][]string{{"来源键", "来源版本", "人员号", "姓名"}, {"s7", "v1", "2E8", "测试七"}}}})
	ensure(t, err)
	for _, v := range []object{importBody(raw, "xlsx"), importBody([]byte("来源键,来源版本,人员号,姓名\ns7,v1,2E8,测试七"), "csv")} {
		importWire(t, srv, f, v)
	}
}

// importWire 与处理器测试使用相同核准登录，检查报告无缓存、行列与原因码。
func importWire(t *testing.T, srv *httptest.Server, f *fixture, q object) {
	t.Helper()
	code, receipt := personnelPost(srv, f.token, importPath+"upload", q)
	if code != 200 {
		t.Fatal("上传失败", code)
	}
	query := object{"objectId": "a", "requestId": q["requestId"]}
	got := importResult(t, f, query)
	if got["errors"] != float64(1) || got["batchId"] != receipt["batchId"] {
		t.Fatal("受理号与行数")
	}
	// 回读真正传输的字节，不能只判断下载请求返回状态。
	code, file := personnelPost(srv, f.token, importPath+"report", query)
	if code != 200 {
		t.Fatal("下载失败", code)
	}
	checkReportWire(t, file)
}

// checkReportWire 对照实际错误报告编号。
func checkReportWire(t *testing.T, file object) {
	t.Helper()
	data, err := base64.StdEncoding.DecodeString(file["content"].(string))
	ensure(t, err)
	sheets, err := perfile.ReadWorkbook(data)
	ensure(t, err)
	if sheets[0].Rows[1][3] != "TEXT_ID" {
		t.Fatal("未提示编号格式")
	}
}

// TestPERImportCheckDenied 只有导入许可不能继承错误报告领取资格。
func TestPERImportCheckDenied(t *testing.T) {
	t.Setenv("PLAT_PER_MATERIAL_DIR", t.TempDir())
	f := personnelFixture(t, importCatalog)
	id, login := bindEditor(t, f)
	perDirect(t, f, id, "import")
	reader := directLogin(t, f, login)
	q := importSample()
	reader.call(t, importPath+"upload", q, 200)
	query := object{"objectId": "a", "requestId": q["requestId"]}
	importResult(t, reader, query)
	reader.call(t, importPath+"report", query, 403)
	// 相同请求号不能替换映射或办理方式。
	q["mode"] = "UPDATE"
	reader.call(t, importPath+"upload", q, 409)
	ctx := viewer.NewSystemViewerContext(t.Context())
	if f.db.Client.HcmPerBatch.Query().CountX(ctx) != 1 {
		t.Fatal("重放新增批次")
	}
}
