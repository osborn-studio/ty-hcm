// 工资文件通过真实授权、异步签发、回环下载和工作簿回读完成正向验收。
package server_test

import (
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"net/http/httptest"
	"reflect"
	"strconv"
	"strings"
	"testing"
	"time"

	// 持久记录与工作簿读取器用于核对批次、切片和实际下载内容。
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperartifact"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperslice"
	"go-wind-admin/app/admin/service/internal/perfile"
	"go-wind-admin/pkg/entgo/viewer"
)

// 导出回查与下载使用各自独立的真实路由。
const (
	exportProgressPath = "enterprise-personnel/exports/progress"
	exportDownloadPath = "enterprise-personnel/exports/download"
	exportPollInterval = 100 * time.Millisecond
	exportPollTimeout  = 20 * time.Second
)

// payrollExportIssue 保存同一次签发所需的原始预览和受理证据。
type payrollExportIssue struct {
	spec    object // 真实入职及主核算范围
	request object // 首次签发的完整请求
	preview object // 服务端真实预览及快照
	reply   object // 后台完成的签发回执
}

// payrollExportCatalog 扩展完整工资名册，并加入无流程的独立签发和下载动作。
func payrollExportCatalog(items []object) []object {
	items = payrollRosterItems(items)
	// 文件写字段用于签发，读字段用于下载，两者均只覆盖无状态动作。
	for _, action := range []string{"payroll_issue", "payroll_download"} {
		access := "write"
		if action == "payroll_download" {
			access = "read"
		}
		profile := object{"fields": object{"file": []string{access}}, "states": []string{"STATELESS"}}
		items = append(items, object{"id": "per." + action, "resource": "personnel", "action": action, "name": "工资文件" + action, "objects": items[0]["objects"], "profile": profile})
	}
	return items
}

// livePayrollExport 建立完整入职，并按相同业务日直授名册、签发和下载。
func livePayrollExport(t *testing.T) (*approvalEnv, object, object) {
	t.Helper()
	a := approvalAt(t, payrollExportCatalog, "4001")
	id := payrollReaderID(t, a)
	payrollRosterGrant(t, a.fixture, id, a.book.TimeZone)
	payrollExportGrant(t, a, "payroll_issue")
	download := payrollExportGrant(t, a, "payroll_download")
	// 以下步骤复用真实入职、独立审批和到岗执行链。
	spec := onboardFixture(t, a)
	out := executionReady(t, a)
	authorizeOnboard(t, a, spec)
	approvalConfirm(t, a.reader, entryAction(out, "DISPATCH"))
	verifyOnboard(t, a)
	requirePayrollRosterCoverage(t, a, spec)
	return a, spec, download
}

// payrollExportGrant 给当前查阅人直授独立动作，业务日覆盖完整工资期间。
func payrollExportGrant(t *testing.T, a *approvalEnv, action string) object {
	t.Helper()
	q := directRequest(t, a.fixture, payrollReaderID(t, a), "GRANT")
	q["itemId"] = "per." + action
	// 不使用直授助手的默认两日范围，避免入职月或次月失去文件权限。
	days := payrollRosterDays(t, a.book.TimeZone)
	q["dateFrom"], q["dateTo"] = days.first, days.last
	return directCommit(t, a.fixture, q)
}

// TestPERExportPayrollIssueDownloadLoopback 验证签发幂等、真实文件、切片落库和撤权失效。
func TestPERExportPayrollIssueDownloadLoopback(t *testing.T) {
	a, spec, grant := livePayrollExport(t)
	srv := httptest.NewServer(a.reader.http)
	defer srv.Close()
	// 创建、重放、改意图和回查均使用同一真实登录会话。
	issued := issuePayrollExport(t, srv, a, spec)
	requirePayrollExportReplay(t, srv, a, issued)
	requirePayrollExportProgress(t, srv, a.reader.token, issued.reply)
	requirePayrollExportPersistence(t, a, issued)
	// 下载后必须实际解码、计算摘要并回读中文工作簿。
	file := requirePayrollExportDownload(t, srv, a.reader.token, issued.reply)
	requirePayrollExportFile(t, issued, file)
	requirePayrollExportDigestConflict(t, srv, a.reader.token, issued.reply)
	// 只撤销下载资格，原会话中的旧文件凭据也必须立即失效。
	revokePayrollDownload(t, a, grant)
	requirePayrollExportStatus(t, exportPost(srv, a.reader.token, exportDownloadPath, payrollExportDownloadBody(issued.reply)), 403)
}

// issuePayrollExport 以真实预览快照受理批次，等待后台完成后核对版本证据。
func issuePayrollExport(t *testing.T, srv *httptest.Server, a *approvalEnv, spec object) payrollExportIssue {
	t.Helper()
	preview := payrollPreview(t, a.reader, payrollQuery(spec), 200)
	checkPayrollReply(t, a, spec, preview)
	request := exportCreateBody(payrollQuery(spec), preview["snapshot"])
	got := exportPost(srv, a.reader.token, exportCreatePath, request)
	accepted := requireExportAccepted(t, got, request)
	reply := requireExportCompleted(t, srv, a.reader.token, accepted)
	requirePayrollExportCreated(t, reply, request, preview)
	return payrollExportIssue{spec: spec, request: request, preview: preview, reply: reply}
}

// requirePayrollExportStatus 只接受预期 HTTP 状态并返回受控 JSON 正文。
func requirePayrollExportStatus(t *testing.T, got exportReply, want int) object {
	t.Helper()
	if got.code != want {
		t.Fatalf("工资文件请求期望 %d 实际 %d 原因 %v", want, got.code, got.body["reason"])
	}
	return got.body
}

// requireExportAccepted 共用真实受理断言，首次创建不得提前取得成品版本。
func requireExportAccepted(t *testing.T, got exportReply, request object) object {
	t.Helper()
	if got.code != 200 {
		t.Fatalf("导出创建期望 200 实际 %d 原因 %v", got.code, got.body["reason"])
	}
	out := got.body
	// 原请求号、批次号和导出类型构成后续查询的固定受理证据。
	if out["state"] != "RECEIVED" || out["requestId"] != request["requestId"] || out["kind"] != request["kind"] {
		t.Fatal("导出首次创建未返回原请求的 RECEIVED 受理", out)
	}
	batchID, ok := out["batchId"].(string)
	if !ok || batchID == "" || (out["version"] != nil && out["version"] != "") {
		t.Fatal("导出受理缺少批次号或提前返回成品版本", out)
	}
	return out
}

// requireExportCompleted 按原请求号每 100 毫秒查询真实进度，至多等待 20 秒。
func requireExportCompleted(t *testing.T, srv *httptest.Server, token string, accepted object) object {
	t.Helper()
	deadline := time.Now().Add(exportPollTimeout)
	for {
		q := object{"requestId": accepted["requestId"]}
		got := exportPost(srv, token, exportProgressPath, q)
		progress := requirePayrollExportStatus(t, got, 200)
		if exportProgressCompleted(t, accepted, progress) {
			return progress
		}
		// 失败和过期已在状态断言中拒绝，此处只限制未结任务的等待时间。
		if !time.Now().Before(deadline) {
			t.Fatal("导出批次在 20 秒内未完成", accepted["requestId"], progress)
		}
		time.Sleep(exportPollInterval)
	}
}

// exportProgressCompleted 核对进度始终属于原批次，并拒绝失败、过期和未知状态。
func exportProgressCompleted(t *testing.T, accepted, progress object) bool {
	t.Helper()
	for _, key := range []string{"requestId", "batchId", "kind"} {
		if progress[key] != accepted[key] {
			t.Fatal("导出进度更换了请求、批次或类型", key, progress[key], accepted[key])
		}
	}
	// 只有完成状态可以进入原有签发、下载和数据回读断言。
	switch progress["state"] {
	case "COMPLETED":
		return true
	case "RECEIVED", "PROCESSING":
		return false
	default:
		t.Fatal("导出批次失败、过期或状态未知", progress)
		return false
	}
}

// requirePayrollExportCreated 核对完成状态、非空批次版本摘要及真实行数。
func requirePayrollExportCreated(t *testing.T, reply, request, preview object) {
	t.Helper()
	// 四项引用均为客户端后续回查或取件必须原样出示的非空文本。
	for _, key := range []string{"requestId", "batchId", "version", "digest"} {
		if value, ok := reply[key].(string); !ok || value == "" {
			t.Fatal("工资签发缺少必要引用", key, reply[key])
		}
	}
	decoded, err := hex.DecodeString(reply["digest"].(string))
	if err != nil || len(decoded) != sha256.Size {
		t.Fatal("工资签发摘要不是 SHA-256 十六进制文本")
	}
	if reply["state"] != "COMPLETED" || reply["kind"] != "PAYROLL" || reply["requestId"] != request["requestId"] || reply["rows"] != preview["rows"] {
		t.Fatal("工资签发状态、类型、请求号或行数不符", reply)
	}
}

// requirePayrollExportReplay 原号同载荷复用原批次，同号改工资月必须冲突。
func requirePayrollExportReplay(t *testing.T, srv *httptest.Server, a *approvalEnv, issued payrollExportIssue) {
	t.Helper()
	replayed := exportPost(srv, a.reader.token, exportCreatePath, issued.request)
	requirePayrollExportSame(t, issued.reply, requirePayrollExportStatus(t, replayed, 200))
	// 只变更查询意图，保留原请求号和真实预览快照。
	changed := exportCreateBody(payrollNextMonthQuery(t, issued.spec), issued.preview["snapshot"])
	changed["requestId"] = issued.request["requestId"]
	requirePayrollExportStatus(t, exportPost(srv, a.reader.token, exportCreatePath, changed), 409)
}

// requirePayrollExportSame 核对重放不会更换批次、版本、摘要或行数。
func requirePayrollExportSame(t *testing.T, want, got object) {
	t.Helper()
	for _, key := range []string{"requestId", "batchId", "state", "kind", "version", "digest", "rows"} {
		if got[key] != want[key] {
			t.Fatal("原号重放未复用原签发结果", key, got[key], want[key])
		}
	}
}

// requirePayrollExportProgress 只传请求号回查，结果必须与原签发回执一致。
func requirePayrollExportProgress(t *testing.T, srv *httptest.Server, token string, created object) {
	t.Helper()
	q := object{"requestId": created["requestId"]}
	progress := requirePayrollExportStatus(t, exportPost(srv, token, exportProgressPath, q), 200)
	if !reflect.DeepEqual(progress, created) {
		t.Fatal("按请求号回查的签发结果不一致", progress, created)
	}
}

// requirePayrollExportPersistence 回读真实批次、双文件签发证据和该批切片。
func requirePayrollExportPersistence(t *testing.T, a *approvalEnv, issued payrollExportIssue) {
	t.Helper()
	reply := issued.reply
	batchID, err := strconv.ParseInt(reply["batchId"].(string), 10, 64)
	ensure(t, err)
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	batch := db.HcmPerBatch.GetX(ctx, batchID)
	roster := db.HcmPerArtifact.Query().Where(hcmperartifact.BatchID(batchID), hcmperartifact.Kind("ROSTER")).OnlyX(ctx)
	manifest := db.HcmPerArtifact.Query().Where(hcmperartifact.BatchID(batchID), hcmperartifact.Kind("MANIFEST")).OnlyX(ctx)
	requirePayrollExportArtifact(t, "ROSTER", roster.State, roster.ArchiveRef)
	requirePayrollExportArtifact(t, "MANIFEST", manifest.State, manifest.ArchiveRef)
	if batch.State != "COMPLETED" || roster.FileVersion != reply["version"] || roster.Digest != reply["digest"] {
		t.Fatal("库中批次或名册文件签发证据不符")
	}
	// 切片数量与行证据均按当前签发批次核验。
	requirePayrollExportSlices(t, a, batchID, issued)
}

// requirePayrollExportArtifact 要求每种用途的文件均已签发且有归档凭证。
func requirePayrollExportArtifact(t *testing.T, kind, state string, archiveRef *string) {
	t.Helper()
	if state != "ISSUED" || archiveRef == nil || *archiveRef == "" {
		t.Fatalf("%s 文件未签发或缺少归档引用", kind)
	}
}

// requirePayrollExportSlices 保留切片数核验，并回查版本、实际交集和行摘要。
func requirePayrollExportSlices(t *testing.T, a *approvalEnv, batchID int64, issued payrollExportIssue) {
	t.Helper()
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	rows := db.HcmPerSlice.Query().Where(hcmperslice.BatchID(batchID)).AllX(ctx)
	if len(rows) != int(issued.reply["rows"].(float64)) {
		t.Fatal("库中签发切片数与文件行数不符", len(rows), issued.reply["rows"])
	}
	row := oneRoster(t, issued.preview)
	segment := db.HcmPerSegment.Query().OnlyX(ctx)
	// 预览止日含当天，持久化交集使用下个自然日作为排他截止。
	first := payrollExportDay(t, row["monthFirst"])
	until := payrollExportDay(t, row["monthLast"]).AddDate(0, 0, 1)
	if rows[0].SegmentVersion != segment.Version || !rows[0].FromDay.Equal(first) || !rows[0].UntilDay.Equal(until) || rows[0].RowDigest != row["digest"] {
		t.Fatal("库中切片版本、实际交集或预览行摘要不符")
	}
}

// payrollExportDay 把预览中的自然日文本还原为核验用日期。
func payrollExportDay(t *testing.T, value any) time.Time {
	t.Helper()
	day, err := time.Parse(time.DateOnly, value.(string))
	ensure(t, err)
	return day
}

// payrollExportDownloadBody 原样携带请求号、批次、版本和摘要领取文件。
func payrollExportDownloadBody(reply object) object {
	return object{"requestId": reply["requestId"], "batchId": reply["batchId"], "version": reply["version"], "digest": reply["digest"]}
}

// requirePayrollExportDownload 通过真实回环路由取得非空文件内容。
func requirePayrollExportDownload(t *testing.T, srv *httptest.Server, token string, created object) object {
	t.Helper()
	q := payrollExportDownloadBody(created)
	file := requirePayrollExportStatus(t, exportPost(srv, token, exportDownloadPath, q), 200)
	name, nameOK := file["name"].(string)
	content, contentOK := file["content"].(string)
	if !nameOK || name == "" || !contentOK || content == "" || file["version"] != created["version"] || file["digest"] != created["digest"] {
		t.Fatal("下载文件名、内容、版本或摘要不符")
	}
	return file
}

// requirePayrollExportFile 解码实际 XLSX，并复核内容摘要和全部三张中文表。
func requirePayrollExportFile(t *testing.T, issued payrollExportIssue, file object) {
	t.Helper()
	raw, err := base64.StdEncoding.DecodeString(file["content"].(string))
	ensure(t, err)
	sum := sha256.Sum256(raw)
	digest := hex.EncodeToString(sum[:])
	if digest != file["digest"] || digest != issued.reply["digest"] {
		t.Fatal("实际下载字节的 SHA-256 与签发摘要不符")
	}
	requirePayrollExportWorkbook(t, issued.preview, raw)
}

// requirePayrollExportWorkbook 逐表比较真实预览字段、统计和空异常清单。
func requirePayrollExportWorkbook(t *testing.T, preview object, raw []byte) {
	t.Helper()
	sheets, err := perfile.ReadWorkbook(raw)
	ensure(t, err)
	if len(sheets) != 3 {
		t.Fatal("工资工作簿数量错误", len(sheets))
	}
	want := [][][]string{payrollExportDetail(t, preview), payrollExportStats(t, preview), {{"异常代码"}}}
	// 名称、顺序、文本内容和文本单元格类型必须同时满足。
	for index, name := range []string{"分段明细", "统计", "受控异常清单"} {
		if sheets[index].Name != name || !reflect.DeepEqual(sheets[index].Rows, want[index]) || len(sheets[index].Numbers) != 0 {
			t.Fatalf("工资工作表 %s 回读不符，实际 %q 期望 %q", name, sheets[index].Rows, want[index])
		}
	}
}

// payrollExportDetail 按固定中文列序从真实预览行生成完整明细期望。
func payrollExportDetail(t *testing.T, preview object) [][]string {
	t.Helper()
	row := oneRoster(t, preview)
	keys := payrollExportKeys()
	cells := make([]string, 0, len(keys))
	// 每列直接读取真实预览，空字符串仍保留其固定列位。
	for _, key := range keys {
		cells = append(cells, payrollExportCell(t, row, key))
	}
	return [][]string{payrollExportHeaders(), cells}
}

// payrollExportHeaders 固定二十七列中文标题，顺序与工作簿实现协议一致。
func payrollExportHeaders() []string {
	return []string{
		"人员号", "工号", "雇佣号", "段号", "种类", "雇主", "归属门店", "实际工作地",
		"组织编号", "组织版本", "岗位", "计薪份额", "FTE", "工资组", "发薪方", "币种",
		"实际段首日", "实际段末日", "月内首日", "月内末日", "父段号", "原单号", "来源修订号",
		"批准修订序号", "主核算账套", "行摘要", "不可计薪",
	}
}

// payrollExportKeys 按中文表头逐列给出真实预览的 JSON 字段名。
func payrollExportKeys() []string {
	return []string{
		"personNo", "staffNo", "employmentNo", "segmentNo", "kind", "company", "store", "worksite",
		"orgId", "orgVersion", "position", "share", "fte", "payGroup", "payor", "currency",
		"first", "last", "monthFirst", "monthLast", "parentSegment", "caseId", "revisionId",
		"approvalVersion", "bookId", "digest", "nonPayable",
	}
}

// payrollExportCell 将预览默认值还原为空文本或明确的中文布尔值。
func payrollExportCell(t *testing.T, row object, key string) string {
	t.Helper()
	if key == "nonPayable" {
		return payrollFileFlag(row[key] == true)
	}
	value := row[key]
	if value == nil {
		return ""
	}
	text, ok := value.(string)
	if !ok {
		t.Fatal("工资预览字段不是文本", key, value)
	}
	// 其他预览列只接受原始文本，避免隐式转换掩盖类型漂移。
	return text
}

// payrollExportStats 按真实预览核对五项统计、可采用结论和快照。
func payrollExportStats(t *testing.T, preview object) [][]string {
	t.Helper()
	header := []string{"人员数", "雇佣数", "任职段数", "非重复计薪份额数", "输出行数", "可采用", "快照"}
	values := make([]string, 0, len(header))
	// 数值统计由 JSON 数字还原为十进制文本，不使用文件行数反推其他统计。
	for _, key := range []string{"people", "employments", "segments", "payable", "rows"} {
		values = append(values, payrollExportNumber(t, preview[key]))
	}
	values = append(values, payrollFileFlag(preview["eligible"] == true), preview["snapshot"].(string))
	return [][]string{header, values}
}

// payrollExportNumber 只接受预览中的非负整数统计。
func payrollExportNumber(t *testing.T, value any) string {
	t.Helper()
	number, ok := value.(float64)
	if !ok || number < 0 || number != float64(uint64(number)) {
		t.Fatal("工资预览统计不是非负整数", value)
	}
	return strconv.FormatUint(uint64(number), 10)
}

// payrollFileFlag 使用中文表达工作簿中的布尔值。
func payrollFileFlag(value bool) string {
	if value {
		return "是"
	}
	return "否"
}

// requirePayrollExportDigestConflict 错摘要不得取回文件或泄露内部错误。
func requirePayrollExportDigestConflict(t *testing.T, srv *httptest.Server, token string, created object) {
	t.Helper()
	q := payrollExportDownloadBody(created)
	q["digest"] = strings.Repeat("0", 64)
	if q["digest"] == created["digest"] {
		q["digest"] = strings.Repeat("f", 64)
	}
	requirePayrollExportStatus(t, exportPost(srv, token, exportDownloadPath, q), 409)
}

// revokePayrollDownload 通过真实直授撤销流程收回当前用户的下载资格。
func revokePayrollDownload(t *testing.T, a *approvalEnv, receipt object) {
	t.Helper()
	q := directRequest(t, a.fixture, payrollReaderID(t, a), "REVOKE")
	q["recordId"], q["recordVersion"] = receipt["id"], receipt["version"]
	directCommit(t, a.fixture, q)
}
