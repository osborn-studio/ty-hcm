//go:build perlive && linux

// 本文件通过真实回环服务验收一万行人员文件的分块上传与异步预检。
package server_test

import (
	"bytes"
	"encoding/base64"
	"encoding/csv"
	"strconv"
	"testing"
	"time"

	// Ent 只用于完成后的持久化计数与逐项核验。
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperbatch"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmpergroup"
	"go-wind-admin/app/admin/service/internal/perfile"
	"go-wind-admin/app/admin/service/internal/perstore"
	"go-wind-admin/pkg/entgo/viewer"
)

// 上传样本的规模、分块、来源版本和预检时限均遵循本次核准口径。
const (
	perAcceptanceUploadTotal   = 10000              // 合法数据行数恰为核准上限
	perAcceptanceUploadChunk   = perstore.ChunkSize // 非末块严格采用服务规定的完整分块大小
	perAcceptanceUploadVersion = "1"                // 来源版本使用与批准修订一致的规范文本
	perAcceptanceUploadLimit   = 60 * time.Second   // 上传至预检完成的总时限
)

// 来源批准、受控原件和模板均在首个上传分块计时前准备。
// TestPERAcceptanceUpload 验证万人真实上传、全量合格入库且没有人员事实副作用。
func TestPERAcceptanceUpload(t *testing.T) {
	t.Setenv("PER_LAB_QUIET", "1")
	m := perAcceptanceUploadFixture(t)
	raw := perAcceptanceUploadSource(t, m.reader)
	before := perAcceptanceUploadFacts(t, m)
	// 计时从首个分块开始，不含夹具、模板和文件生成。
	started := time.Now()
	request, accepted, parts := perAcceptanceUploadParts(t, m.reader, raw)
	out, polls, elapsed := perAcceptanceUploadWait(t, m.reader, request, started)
	perAcceptanceUploadReceipt(t, accepted, out, elapsed)
	// 终态后再核对唯一批次、全部组行、空报告及人员事实。
	stored := perAcceptanceUploadStored(t, m, out)
	if after := perAcceptanceUploadFacts(t, m); after != before {
		t.Fatal("导入预检改变了正式人员事实")
	}
	perAcceptanceUploadReport(t, m.reader, request)
	t.Logf("PER_UPLOAD rows=%d groups=%d items=%d batches=1 parts=%d polls=%d errors=0 bytes=%d elapsedMS=%d",
		perAcceptanceUploadTotal, stored[0], stored[1], parts, polls, len(raw), elapsed.Milliseconds())
}

// perAcceptanceUploadFixture 建立单次签认夹具并拒绝进程内降级。
func perAcceptanceUploadFixture(t *testing.T) *matchEnv {
	t.Helper()
	_ = perLabDSN(t)
	m := applySession(t)
	lab, ok := m.reader.http.(*perLabService)
	if !perLabExternal() || !ok || lab.addr == "" {
		t.Fatal("当前上传夹具未接入本轮真实回环服务")
	}
	// 批准与原件属于计时外夹具，不触发任何正式人员办理。
	perAcceptanceUploadProofs(t, m)
	return m
}

// perAcceptanceUploadTemplate 下载并解析当前核准 CSV 模板。
func perAcceptanceUploadTemplate(t *testing.T, f *fixture) ([]byte, map[string]int) {
	t.Helper()
	q := object{"objectId": "a", "tab": "人员", "format": "csv"}
	file := f.call(t, importPath+"template", q, 200)
	raw, err := base64.StdEncoding.DecodeString(file["content"].(string))
	ensure(t, err)
	rows, err := perfile.ReadCSV(raw)
	ensure(t, err)
	if len(rows) != 1 {
		t.Fatal("核准模板不应自带数据行")
	}
	columns, err := perfile.ColumnIndex(rows[0], nil)
	ensure(t, err)
	// 原始模板与列位置共同保证后续样本字段不漂移。
	return raw, columns
}

// perAcceptanceUploadSource 在原模板后写入一万条互不相同的合法人员行。
func perAcceptanceUploadSource(t *testing.T, f *fixture) []byte {
	t.Helper()
	template, columns := perAcceptanceUploadTemplate(t, f)
	var buf bytes.Buffer
	_, _ = buf.Write(template)
	writer := csv.NewWriter(&buf)
	// 每个号码、来源键和姓名均按独立序号生成。
	for number := 1; number <= perAcceptanceUploadTotal; number++ {
		ensure(t, writer.Write(perAcceptanceUploadRecord(columns, number)))
	}
	writer.Flush()
	ensure(t, writer.Error())
	if buf.Len() > perfile.MaxFile {
		t.Fatal("合成文件超过核准容量")
	}
	raw := buf.Bytes()
	perAcceptanceUploadSourceCheck(t, raw)
	return raw
}

// perAcceptanceUploadRecord 按模板列位置写入长人员号及规范来源版本。
func perAcceptanceUploadRecord(columns map[string]int, number int) []string {
	value := perAcceptanceUploadNumber(number)
	row := make([]string, len(columns))
	row[columns["来源键"]] = "upload-" + value
	row[columns["来源版本"]] = perAcceptanceUploadVersion
	row[columns["人员号"]] = value
	row[columns["姓名"]] = "合成员工" + value
	return row
}

// perAcceptanceUploadSourceCheck 在实际文件字节中核对行数、长号、前导零和唯一性。
func perAcceptanceUploadSourceCheck(t *testing.T, raw []byte) {
	t.Helper()
	rows, err := perfile.ReadCSV(raw)
	ensure(t, err)
	columns, err := perfile.ColumnIndex(rows[0], nil)
	ensure(t, err)
	if len(rows) != perAcceptanceUploadTotal+1 {
		t.Fatal("实际文件不是一万条数据行")
	}
	seen := make(map[string]bool, perAcceptanceUploadTotal*2)
	// 只扫描内存中的实际文件，不产生任何业务请求。
	for _, row := range rows[1:] {
		perAcceptanceUploadSourceRow(t, row, columns, seen)
	}
}

// perAcceptanceUploadParts 依次真实上传所有分块并返回原请求与受理回执。
func perAcceptanceUploadParts(t *testing.T, f *fixture, raw []byte) (object, object, int) {
	t.Helper()
	q := importBody(raw, "csv")
	parts := (len(raw) + perAcceptanceUploadChunk - 1) / perAcceptanceUploadChunk
	q["parts"] = parts
	if parts < 2 {
		t.Fatal("一万行文件必须实际分块")
	}
	var accepted object
	// 每块沿用同一摘要和请求号，末块才允许受理。
	for part := 1; part <= parts; part++ {
		from := (part - 1) * perAcceptanceUploadChunk
		to := min(from+perAcceptanceUploadChunk, len(raw))
		q["part"], q["content"] = part, base64.StdEncoding.EncodeToString(raw[from:to])
		accepted = f.call(t, importPath+"upload", q, 200)
		perAcceptanceUploadPart(t, accepted, part, parts)
	}
	return q, accepted, parts
}

// perAcceptanceUploadPart 区分分块接收与最终异步受理。
func perAcceptanceUploadPart(t *testing.T, out object, part, parts int) {
	t.Helper()
	if part < parts {
		if out["state"] != "RECEIVING" || out["receivedPart"] != float64(part) {
			t.Fatal("中间分块状态或序号不正确")
		}
		return
	}
	if out["state"] != "RECEIVED" || out["batchId"] == nil {
		t.Fatal("末块未建立异步预检受理")
	}
}

// perAcceptanceUploadWait 使用原请求号轮询，直到出现最终预检状态。
func perAcceptanceUploadWait(t *testing.T, f *fixture, request object, started time.Time) (object, int, time.Duration) {
	t.Helper()
	query := object{"objectId": "a", "requestId": request["requestId"]}
	for polls := 1; ; polls++ {
		if time.Since(started) >= perAcceptanceUploadLimit {
			t.Fatal("上传与异步预检超过六十秒")
		}
		out := f.call(t, importPath+"progress", query, 200)
		// 已接收和预检中之外的状态由回执核验判定。
		if out["state"] != "RECEIVED" && out["state"] != "CHECKING" {
			return out, polls, time.Since(started)
		}
		time.Sleep(25 * time.Millisecond)
	}
}

// perAcceptanceUploadReceipt 核对万行零错误、签认资格、原批次和总耗时。
func perAcceptanceUploadReceipt(t *testing.T, accepted, out object, elapsed time.Duration) {
	t.Helper()
	valid := out["state"] == "WAITING" && out["count"] == float64(perAcceptanceUploadTotal)
	valid = valid && out["errors"] == float64(0) && out["eligible"] == true
	if !valid || out["batchId"] != accepted["batchId"] || out["digest"] != accepted["digest"] {
		t.Fatal("预检回执、原批次或合格统计不符")
	}
	if elapsed > perAcceptanceUploadLimit {
		t.Fatal("上传与异步预检超过六十秒")
	}
}

// perAcceptanceUploadStored 核对唯一导入批次及该批全部分组和来源行。
func perAcceptanceUploadStored(t *testing.T, m *matchEnv, out object) [2]int {
	t.Helper()
	ctx := viewer.NewSystemViewerContext(t.Context())
	db := m.db.Client
	id := perAcceptanceUploadBatchID(t, out["batchId"])
	batch := db.HcmPerBatch.Query().Where(hcmperbatch.ID(id), hcmperbatch.Kind("IMPORT"), hcmperbatch.State("WAITING")).OnlyX(ctx)
	groups := db.HcmPerGroup.Query().Where(hcmpergroup.BatchID(id)).AllX(ctx)
	items := db.HcmPerItem.Query().AllX(ctx)
	if db.HcmPerBatch.Query().CountX(ctx) != 1 || batch.Digest != out["digest"] {
		t.Fatal("持久化导入批次不唯一或摘要不符")
	}
	perAcceptanceUploadGroups(t, groups)
	perAcceptanceUploadItems(t, groups, items)
	// 仅汇总安全数量，避免失败诊断暴露人员原文。
	return [2]int{len(groups), len(items)}
}

// perAcceptanceUploadBatchID 将 JSON 文本批次号无损转为存储主键。
func perAcceptanceUploadBatchID(t *testing.T, value any) int64 {
	t.Helper()
	raw, ok := value.(string)
	if !ok {
		t.Fatal("批次号不是文本")
	}
	id, err := strconv.ParseInt(raw, 10, 64)
	ensure(t, err)
	if id <= 0 {
		t.Fatal("批次号不是正整数")
	}
	return id
}

// perAcceptanceUploadGroups 确认一万个独立组均合格且尚未生成业务原单。
func perAcceptanceUploadGroups(t *testing.T, groups []*ent.HcmPerGroup) {
	t.Helper()
	if len(groups) != perAcceptanceUploadTotal {
		t.Fatal("入库独立组数不是一万")
	}
	seen := make(map[string]bool, len(groups))
	// 所有组已在一次查询中取出，循环内不访问数据库。
	for _, group := range groups {
		valid := group.State == "ELIGIBLE" && group.IssueCode == nil && !seen[group.GroupKey]
		if !valid || group.CaseID != nil || group.RevisionID != nil {
			t.Fatal("预检组存在错误、重复或正式业务变更")
		}
		seen[group.GroupKey] = true
	}
}

// perAcceptanceUploadGroupIDs 在内存中建立本批组的关联白名单。
func perAcceptanceUploadGroupIDs(groups []*ent.HcmPerGroup) map[int64]bool {
	ids := make(map[int64]bool, len(groups))
	for _, group := range groups {
		ids[group.ID] = true
	}
	return ids
}

// perAcceptanceUploadItems 逐行核对原批次关联、唯一位置及空错误集。
func perAcceptanceUploadItems(t *testing.T, groups []*ent.HcmPerGroup, items []*ent.HcmPerItem) {
	t.Helper()
	ids := perAcceptanceUploadGroupIDs(groups)
	rows, keys := make(map[int32]bool, len(items)), make(map[string]bool, len(items))
	// 逐行只检查批量回读结果，不在循环中查询数据库。
	for _, item := range items {
		valid := ids[item.GroupID] && item.RowNo >= 2 && item.RowNo <= perAcceptanceUploadTotal+1 && !rows[item.RowNo]
		valid = valid && item.SourceSystem == "staff" && item.SourceKind == "人员" && item.SheetKey == "人员"
		valid = valid && len(item.SourceKey) == 64 && len(item.SourceVersion) == 64 && !keys[item.SourceKey]
		valid = valid && len(item.Digest) == 64 && item.DataRef != "" && string(item.Issues) == "[]"
		if !valid {
			t.Fatal("入库来源行关联、唯一性或错误集不符")
		}
		rows[item.RowNo], keys[item.SourceKey] = true, true
	}
	// 最终只核对来源行及原行号的完整数量。
	if len(items) != perAcceptanceUploadTotal || len(rows) != perAcceptanceUploadTotal {
		t.Fatal("入库来源行数或原行号数量不是一万")
	}
}

// perAcceptanceUploadFacts 一次性读取上传前后需保持不变的正式人员事实计数。
func perAcceptanceUploadFacts(t *testing.T, m *matchEnv) [9]int {
	t.Helper()
	ctx := viewer.NewSystemViewerContext(t.Context())
	db := m.db.Client
	return [9]int{
		db.HcmPerPerson.Query().CountX(ctx), db.HcmPerEmployment.Query().CountX(ctx),
		db.HcmPerSegment.Query().CountX(ctx), db.HcmPerIdentifier.Query().CountX(ctx),
		db.HcmPerTerm.Query().CountX(ctx), db.HcmPerSeat.Query().CountX(ctx),
		db.HcmPerCounter.Query().CountX(ctx), db.HcmPerChange.Query().CountX(ctx),
		db.HcmPerEffect.Query().CountX(ctx),
	}
}

// perAcceptanceUploadReport 实际下载并打开错误工作簿，确认仅有表头。
func perAcceptanceUploadReport(t *testing.T, f *fixture, request object) {
	t.Helper()
	query := object{"objectId": "a", "requestId": request["requestId"]}
	report := f.call(t, importPath+"report", query, 200)
	raw, err := base64.StdEncoding.DecodeString(report["content"].(string))
	ensure(t, err)
	sheets, err := perfile.ReadWorkbook(raw)
	ensure(t, err)
	if len(sheets) != 1 || len(sheets[0].Rows) != 1 {
		t.Fatal("零错误预检生成了错误明细")
	}
}
