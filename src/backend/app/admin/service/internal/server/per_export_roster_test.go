// 普通当前名册通过真实登录、回环 HTTP 和实际工作簿回读验收。
package server_test

import (
	"crypto/rand"
	"encoding/base64"
	"maps"
	"net/http/httptest"
	"slices"
	"testing"

	// 内部目录和工作簿读取器用于建立真实授权并解析下载内容。
	"go-wind-admin/app/admin/service/internal/data/ent/user"
	"go-wind-admin/app/admin/service/internal/perfile"
	"go-wind-admin/pkg/entgo/viewer"
)

// 普通名册导出、进度和下载分别使用已发布的真实路由。
const (
	rosterExportDownloadPath = "enterprise-personnel/exports/download"
	rosterExportProgressPath = "enterprise-personnel/exports/progress"
	rosterExportFileLimit    = 10
)

// TestPERExportRosterWorkbook 无权字段和失效快照须拒绝，补授后才能下载原签发文件。
func TestPERExportRosterWorkbook(t *testing.T) {
	a, spec := rosterExportSession(t)
	srv := httptest.NewServer(a.reader.http)
	defer srv.Close()
	q := rosterExportQuery(t, a, spec)
	rosterExportRejections(t, srv, a.reader.token, q)
	created := rosterExportCreate(t, srv, a.reader.token, q)
	// 生成资格不包含下载资格，原批次凭证也不能绕过独立授权。
	denied := exportPost(srv, a.reader.token, rosterExportDownloadPath, rosterExportDownloadBody(created))
	rosterExportStatus(t, denied, 403, "缺少下载权")
	perDirect(t, a.fixture, rosterExportReaderID(t, a), "export_download")
	file := rosterExportDownload(t, srv, a.reader.token, created)
	rosterExportCheckWorkbook(t, file, created)
}

// TestPERExportRosterFileLimit 第十一次新文件受限，但已受理查询和原号重放仍可完成。
func TestPERExportRosterFileLimit(t *testing.T) {
	a, spec := rosterExportSession(t)
	srv := httptest.NewServer(a.reader.http)
	defer srv.Close()
	q := rosterExportQuery(t, a, spec)
	request, accepted := rosterExportBurst(t, srv, a.reader.token, q)
	// 超限请求必须使用新受理号，避免被误判为原号重放。
	limited := rosterExportBody(q, []string{"staffNo", "name"})
	if limited["requestId"] == request["requestId"] {
		t.Fatal("限流请求意外复用了原受理号")
	}
	requireExportLimited(t, exportPost(srv, a.reader.token, exportCreatePath, limited))
	a.reader.rosterExportReplay(t, srv, request, accepted)
}

// rosterExportItems 扩展名册目录，生成与下载为无流程的独立文件动作。
func rosterExportItems(items []object) []object {
	items = rosterItems(items)
	// 本测试明确授予姓名原文资格，原单引用仍不可读。
	for _, item := range items {
		if item["id"] == "per.roster" {
			fields := item["profile"].(object)["fields"].(object)
			delete(fields, "origin")
			fields["name"] = []string{"read"}
		}
	}
	// 生成与下载分别追加无流程的文件读写资格。
	for _, pair := range [][2]string{{"export", "write"}, {"export_download", "read"}} {
		profile := object{"fields": object{"file": []string{pair[1]}}, "states": []string{"STATELESS"}}
		items = append(items, object{"id": "per." + pair[0], "resource": "personnel", "action": pair[0], "name": "名册" + pair[0], "objects": items[0]["objects"], "profile": profile})
	}
	return items
}

// rosterExportSession 建立真实在职人员，只先授予查看和生成资格。
func rosterExportSession(t *testing.T) (*approvalEnv, object) {
	t.Helper()
	a := approvalAt(t, rosterExportItems, "4001")
	id := rosterExportReaderID(t, a)
	perDirect(t, a.fixture, id, "roster")
	perDirect(t, a.fixture, id, "export")
	spec := onboardFixture(t, a)
	out := executionReady(t, a)
	authorizeOnboard(t, a, spec)
	approvalConfirm(t, a.reader, entryAction(out, "DISPATCH"))
	verifyOnboard(t, a)
	return a, spec
}

// rosterExportReaderID 返回当前合成查阅人的真实账号标识。
func rosterExportReaderID(t *testing.T, a *approvalEnv) uint32 {
	t.Helper()
	ctx := viewer.NewSystemViewerContext(t.Context())
	return a.db.Client.User.Query().Where(user.Username(a.reader.login["username"].(string))).OnlyIDX(ctx)
}

// rosterExportQuery 从真实首屏取得原查询快照和页面姓名期望值。
func rosterExportQuery(t *testing.T, a *approvalEnv, spec object) object {
	t.Helper()
	q := object{"day": spec["arrivalDate"], "staffNo": "0007"}
	page := rosterQuery(t, a.reader, q)
	q["snapshot"] = page["snapshot"]
	row := oneRoster(t, page)
	if q["snapshot"] == nil || q["snapshot"] == "" || row["staffNo"] != "0007" || row["name"] != "合成员工" {
		t.Fatal("名册首屏缺少真实快照或页面姓名不正确")
	}
	// Kratos 默认序列化空值键，两个原单字段都必须精确为空字符串。
	if row["caseId"] != "" || row["revisionNo"] != "" {
		t.Fatal("名册首屏披露了无权原单引用")
	}
	return q
}

// rosterExportBody 每次创建默认使用新受理号，并保留调用方给定字段顺序。
func rosterExportBody(q object, fields []string) object {
	return object{"requestId": rand.Text(), "kind": "EXPORT", "roster": q, "fields": fields}
}

// rosterExportRejections 分别验证字段授权和快照有效性，不能互相替代。
func rosterExportRejections(t *testing.T, srv *httptest.Server, token string, q object) {
	t.Helper()
	denied := rosterExportBody(q, []string{"staffNo", "caseId"})
	rosterExportStatus(t, exportPost(srv, token, exportCreatePath, denied), 403, "无权字段")
	stale := maps.Clone(q)
	stale["snapshot"] = "expired"
	rosterExportStatus(t, exportPost(srv, token, exportCreatePath, rosterExportBody(stale, []string{"staffNo", "name"})), 409, "失效快照")
}

// rosterExportStatus 要求真实 HTTP 返回指定受控状态。
func rosterExportStatus(t *testing.T, got exportReply, want int, scene string) {
	t.Helper()
	if got.code != want {
		t.Fatalf("%s期望 %d 实际 %d 原因 %v", scene, want, got.code, got.body["reason"])
	}
}

// rosterExportCompleted 只接受已完成且签发信息完整的真实进度或重放回执。
func rosterExportCompleted(t *testing.T, got exportReply) object {
	t.Helper()
	rosterExportStatus(t, got, 200, "名册文件受理")
	return rosterExportCompletedBody(t, got.body)
}

// rosterExportCompletedBody 保留完成状态与原签发字段的完整核对。
func rosterExportCompletedBody(t *testing.T, out object) object {
	t.Helper()
	if out["state"] != "COMPLETED" {
		t.Fatal("普通名册导出未完成", out["state"], out["issue"])
	}
	// 下载和回查所需的每个签发字段都必须由服务端实际返回。
	for _, key := range []string{"requestId", "batchId", "version", "digest"} {
		if value, ok := out[key].(string); !ok || value == "" {
			t.Fatal("完成回执缺少签发信息", key)
		}
	}
	return out
}

// rosterExportCreate 按工号、姓名顺序受理并等待生成一条当前名册记录。
func rosterExportCreate(t *testing.T, srv *httptest.Server, token string, q object) object {
	t.Helper()
	body := rosterExportBody(q, []string{"staffNo", "name"})
	accepted := requireExportAccepted(t, exportPost(srv, token, exportCreatePath, body), body)
	out := requireExportCompleted(t, srv, token, accepted)
	rosterExportCompletedBody(t, out)
	if out["kind"] != "EXPORT" || out["rows"] != float64(1) {
		t.Fatal("普通名册导出类型或行数不正确", out["kind"], out["rows"])
	}
	return out
}

// rosterExportDownloadBody 下载必须同时出示原受理号、批次、版本和摘要。
func rosterExportDownloadBody(created object) object {
	return object{"requestId": created["requestId"], "batchId": created["batchId"], "version": created["version"], "digest": created["digest"]}
}

// rosterExportDownload 补齐独立下载权后领取原签发文件。
func rosterExportDownload(t *testing.T, srv *httptest.Server, token string, created object) object {
	t.Helper()
	got := exportPost(srv, token, rosterExportDownloadPath, rosterExportDownloadBody(created))
	rosterExportStatus(t, got, 200, "补齐下载权后下载")
	return got.body
}

// rosterExportCheckWorkbook 实际解码文件，严格核对单表、标题、列顺序和页面姓名。
func rosterExportCheckWorkbook(t *testing.T, file, created object) {
	t.Helper()
	sheets := rosterExportSheets(t, file)
	if file["version"] != created["version"] || file["digest"] != created["digest"] || len(sheets) != 1 {
		t.Fatal("下载文件不是原签发版本或包含额外工作表")
	}
	sheet := sheets[0]
	if sheet.Name != "当前名册" || len(sheet.Rows) != 2 || len(sheet.Numbers) != 0 {
		t.Fatal("当前名册工作表名称、行数或文本单元格不正确")
	}
	// 标题行与数据行均只能保留所选两列及其既定顺序。
	if !slices.Equal(sheet.Rows[0], []string{"工号", "姓名"}) || !slices.Equal(sheet.Rows[1], []string{"0007", "合成员工"}) {
		t.Fatal("当前名册未严格按选择列和页面姓名输出", sheet.Rows)
	}
}

// rosterExportSheets 使用项目真实工作簿读取器解析下载内容。
func rosterExportSheets(t *testing.T, file object) []perfile.Sheet {
	t.Helper()
	content, ok := file["content"].(string)
	if !ok || content == "" {
		t.Fatal("下载回执缺少文件内容")
	}
	raw, err := base64.StdEncoding.DecodeString(content)
	ensure(t, err)
	sheets, err := perfile.ReadWorkbook(raw)
	ensure(t, err)
	return sheets
}

// rosterExportBurst 用十个不同受理号发满额度，每次均等待上一批实际完成。
func rosterExportBurst(t *testing.T, srv *httptest.Server, token string, q object) (object, object) {
	t.Helper()
	var firstRequest, firstAccepted object
	for i := range rosterExportFileLimit {
		request := rosterExportBody(q, []string{"staffNo", "name"})
		accepted := requireExportAccepted(t, exportPost(srv, token, exportCreatePath, request), request)
		completed := requireExportCompleted(t, srv, token, accepted)
		rosterExportCompletedBody(t, completed)
		// 保留首笔完成原件，限流后分别回查和原样重放。
		if i == 0 {
			firstRequest, firstAccepted = request, completed
		}
	}
	return firstRequest, firstAccepted
}

// rosterExportReplay 超限不抹除已受理结果，原号重放仍返回同一签发文件。
func (f *fixture) rosterExportReplay(t *testing.T, srv *httptest.Server, request, accepted object) {
	t.Helper()
	token := f.token
	progress := rosterExportCompleted(t, exportPost(srv, token, rosterExportProgressPath, object{"requestId": request["requestId"]}))
	replayed := rosterExportCompleted(t, exportPost(srv, token, exportCreatePath, request))
	// 进度与重放必须共同指向首批次，不能借重放创建新文件。
	for _, key := range []string{"batchId", "version", "digest"} {
		if progress[key] != accepted[key] || replayed[key] != accepted[key] {
			t.Fatal("限流后回查或原号重放改变了原签发文件", key)
		}
	}
}
