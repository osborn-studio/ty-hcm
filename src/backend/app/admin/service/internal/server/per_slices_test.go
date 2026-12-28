// 工资分段预览使用真实登录、授权、入职原单和回环 HTTP 验收。
package server_test

import (
	"encoding/hex"
	"fmt"
	// 以下依赖用于真实授权及原单回读。
	"go-wind-admin/app/admin/service/internal/data/ent/hcmorgversion"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperbasis"
	"go-wind-admin/app/admin/service/internal/data/ent/user"
	"go-wind-admin/pkg/entgo/viewer"
	"net/http/httptest"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"
)

// payrollPreviewPath 工资预览的真实路由，不含管理端前缀。
const payrollPreviewPath = "enterprise-personnel/payroll/preview"

// TestPERSlicesPreview 以三组登录覆盖授权、原单回读和递进异常。
func TestPERSlicesPreview(t *testing.T) {
	t.Run("缺少必需字段", testPayrollRequiredFields)
	t.Run("授权与合法预览", testPayrollValid)
	t.Run("异常递进", testPayrollIssues)
}

// payrollRosterItems 在独立目录中补齐工资预览所需的只读字段。
func payrollRosterItems(items []object) []object {
	items = rosterItems(items)
	// 原 rosterItems 保持不变，只扩展本测试自己的授权目录。
	for _, item := range items {
		if item["id"] != "per.roster" {
			continue
		}
		fields := item["profile"].(object)["fields"].(object)
		for _, key := range []string{"kind", "worksite", "orgId", "orgVersion", "share", "fte", "payor", "currency", "bookId"} {
			fields[key] = []string{"read"}
		}
	}
	return items
}

// livePayrollRoster 给当前 reader 独立授予扩展名册并建立真实入职。
func livePayrollRoster(t *testing.T) (*approvalEnv, object) {
	t.Helper()
	a := approvalAt(t, payrollRosterItems, "4001")
	// 默认业务日只有两日，入职当月和次月不可全读，改按批准覆盖上月到下月末。
	payrollRosterGrant(t, a.fixture, payrollReaderID(t, a), a.book.TimeZone)
	spec := onboardFixture(t, a)
	out := executionReady(t, a)
	authorizeOnboard(t, a, spec)
	approvalConfirm(t, a.reader, entryAction(out, "DISPATCH"))
	verifyOnboard(t, a)
	requirePayrollRosterCoverage(t, a, spec)
	return a, spec
}

// payrollReaderID 返回查阅人账号，名册直授只能发给本人。
func payrollReaderID(t *testing.T, a *approvalEnv) uint32 {
	t.Helper()
	ctx := viewer.NewSystemViewerContext(t.Context())
	return a.db.Client.User.Query().Where(user.Username(a.reader.login["username"].(string))).OnlyIDX(ctx)
}

// payrollDays 名册直授按批准覆盖的业务日，含首尾。
type payrollDays struct {
	first string // 上月首日
	last  string // 下月末
}

// payrollRosterDays 按账套当地日历给出上月首日至下月末，覆盖入职当月和次月整月。
func payrollRosterDays(t *testing.T, zone string) payrollDays {
	t.Helper()
	today, err := time.Parse(time.DateOnly, accessFixtureDay(t, time.Now(), zone))
	ensure(t, err)
	// 月份运算由日历规范化，上月一日加三个月再退一日即下月末。
	first := time.Date(today.Year(), today.Month()-1, 1, 0, 0, 0, 0, time.UTC)
	last := first.AddDate(0, 3, 0).AddDate(0, 0, -1)
	return payrollDays{first: first.Format(time.DateOnly), last: last.Format(time.DateOnly)}
}

// payrollRosterGrant 由管理员当前选中账套独立授予名册：业务日覆盖上月到下月末，授权时刻仍为当前短期。
func payrollRosterGrant(t *testing.T, f *fixture, id uint32, zone string) object {
	t.Helper()
	q := directRequest(t, f, id, "GRANT")
	q["itemId"] = "per.roster"
	days := payrollRosterDays(t, zone)
	q["dateFrom"], q["dateTo"] = days.first, days.last
	// 上下月的业务日范围也属于这次独立直授的签署内容。
	grantDocument(t, directApproval(t, f, q))
	receipt := directCommit(t, f, q)
	requirePayrollRosterGrant(t, f, receipt, days)
	return receipt
}

// requirePayrollRosterGrant 回读直授原件：业务日按批准覆盖上月到下月末，授权时刻仍是当前短期。
func requirePayrollRosterGrant(t *testing.T, f *fixture, receipt object, days payrollDays) {
	t.Helper()
	id, err := strconv.ParseInt(fmt.Sprint(receipt["id"]), 10, 64)
	ensure(t, err)
	row := f.db.Client.HcmDirectGrant.GetX(viewer.NewSystemViewerContext(t.Context()), id)
	if row.ItemID != "per.roster" || row.Effect != "ALLOW" || row.DateFrom.Format(time.DateOnly) != days.first || row.DateTo.Format(time.DateOnly) != days.last {
		t.Fatal("名册直授未按批准覆盖上月到下月末", row.DateFrom, row.DateTo)
	}
	// 业务日放宽不得延长授权时刻，失效仍在当前一日之内。
	if row.ValidUntil.Sub(row.ValidFrom) > 25*time.Hour || !row.ValidUntil.After(time.Now()) {
		t.Fatal("名册直授时刻不是当前短期", row.ValidFrom, row.ValidUntil)
	}
}

// requirePayrollRosterCoverage 名册业务日须覆盖入职当月及次月整月，否则当月和下月不可全读。
func requirePayrollRosterCoverage(t *testing.T, a *approvalEnv, spec object) {
	t.Helper()
	month := spec["arrivalDate"].(string)[:7]
	days := payrollRosterDays(t, a.book.TimeZone)
	next := payrollNextMonthQuery(t, spec)["month"].(string)
	if days.first > month+"-01" || days.last < payrollMonthEnd(t, next) {
		t.Fatal("名册业务日未覆盖入职当月和次月", days)
	}
}

// payrollQuery 以当前主核算账套和真实入职月份构造请求。
func payrollQuery(spec object) object {
	month := spec["arrivalDate"].(string)[:7]
	return object{"month": month, "company": "co1", "bookId": spec["bookId"], "payGroup": "pay1"}
}

// payrollPreview 通过实际 HTTP 路由读取受控 JSON 响应。
func payrollPreview(t *testing.T, f *fixture, q object, want int) object {
	t.Helper()
	srv := httptest.NewServer(f.http)
	defer srv.Close()
	code, out := personnelPost(srv, f.token, payrollPreviewPath, q)
	if code != want {
		t.Fatalf("工资预览期望 %d 实际 %d 原因 %v", want, code, out["reason"])
	}
	return out
}

// testPayrollRequiredFields 原有 rosterItems 缺新增字段时必须整体拒绝。
func testPayrollRequiredFields(t *testing.T) {
	a, spec := liveRoster(t)
	payrollPreview(t, a.reader, payrollQuery(spec), 403)
}

// testPayrollValid 核对独立名册授权、审批越权、原单、分页和零写入。
func testPayrollValid(t *testing.T) {
	a, spec := livePayrollRoster(t)
	// 审批资格不能代替名册授权。
	payrollPreview(t, a.checker, payrollQuery(spec), 403)
	before := payrollWriteCounts(t, a)
	reply := payrollPreview(t, a.reader, payrollQuery(spec), 200)
	checkPayrollReply(t, a, spec, reply)
	checkPayrollPaging(t, a, spec)
	checkPayrollEmpty(t, a, spec)
	// 预览前后工资交付物与业务命令数量不变。
	if after := payrollWriteCounts(t, a); after != before {
		t.Fatal("工资预览产生了工资或命令写入", before, after)
	}
}

// payrollWriteCounts 记录工资交付物及业务命令的持久化数量。
func payrollWriteCounts(t *testing.T, a *approvalEnv) [5]int {
	t.Helper()
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	return [5]int{db.HcmPerBatch.Query().CountX(ctx), db.HcmPerSlice.Query().CountX(ctx),
		db.HcmPerArtifact.Query().CountX(ctx), db.HcmCommand.Query().CountX(ctx), db.HcmEvent.Query().CountX(ctx)}
}

// checkPayrollReply 核对完整统计、快照、问题和单行字段。
func checkPayrollReply(t *testing.T, a *approvalEnv, spec, reply object) {
	t.Helper()
	for _, key := range []string{"people", "employments", "segments", "payable", "rows"} {
		if reply[key] != float64(1) {
			t.Fatal("工资预览统计错误", key, reply[key])
		}
	}
	// 完整主核算预览必须可采用，并携带非空快照。
	snapshot, ok := reply["snapshot"].(string)
	if reply["eligible"] != true || sizeOf(reply["issues"]) != 0 || !ok || snapshot == "" {
		t.Fatal("完整主核算预览不可采用或缺少快照")
	}
	checkPayrollRow(t, a, spec, oneRoster(t, reply))
}

// payrollSource 从真实人员、任职、组织版本和原单形成逐字段期望值。
func payrollSource(t *testing.T, a *approvalEnv, spec object) object {
	t.Helper()
	ctx, db := viewer.NewSystemViewerContext(t.Context()), a.db.Client
	person, job, segment := db.HcmPerPerson.Query().OnlyX(ctx), db.HcmPerEmployment.Query().OnlyX(ctx), db.HcmPerSegment.Query().OnlyX(ctx)
	org, month := db.HcmOrgVersion.Query().Where(hcmorgversion.OrgID(segment.OrgID)).OnlyX(ctx), spec["arrivalDate"].(string)[:7]
	revision := db.HcmRevision.GetX(ctx, segment.RevisionID)
	// 所有期望字段均来自已持久化的真实来源。
	return object{
		"personNo": person.PersonNo, "staffNo": "0007",
		"employmentNo": job.EmploymentNo, "segmentNo": segment.SegmentNo, "kind": segment.Kind,
		"company": job.EmployerKey, "store": "4001", "worksite": segment.WorksiteKey,
		"orgId": fmt.Sprint(segment.OrgID), "orgVersion": fmt.Sprint(org.ID), "position": segment.PositionKey, "share": segment.ShareKey, "fte": segment.Fte,
		"payGroup": segment.PayGroup, "payor": segment.PayorKey, "currency": segment.Currency,
		// 首末日含当天：实际段开放则 last 留空，月内片止于工资月末。
		"first": segment.ValidFrom.Format(time.DateOnly), "last": "",
		"monthFirst": spec["arrivalDate"], "monthLast": payrollMonthEnd(t, month),
		"parentSegment": "", "caseId": fmt.Sprint(revision.CaseID),
		"revisionId": fmt.Sprint(revision.ID), "approvalVersion": fmt.Sprint(revision.RevisionNo), "bookId": fmt.Sprint(segment.OriginBookID),
	}
}

// payrollMonthEnd 返回工资月最后一个自然日。
func payrollMonthEnd(t *testing.T, month string) string {
	t.Helper()
	first, err := time.Parse("2006-01", month)
	ensure(t, err)
	return first.AddDate(0, 1, -1).Format(time.DateOnly)
}

// checkPayrollRow 核对全部非默认字段、受控摘要和可省略的默认字段。
func checkPayrollRow(t *testing.T, a *approvalEnv, spec, row object) {
	t.Helper()
	source := payrollSource(t, a, spec)
	checkPayrollSourceFields(t, row, source)
	checkPayrollRowKeys(t, row, source)
	requirePayrollRowDigest(t, row)
	if value := row["nonPayable"]; value != nil && value != false {
		t.Fatal("完整行被标记为不可计薪")
	}
}

// checkPayrollSourceFields 要求非默认值存在，同时接纳 ProtoJSON 省略空字符串。
func checkPayrollSourceFields(t *testing.T, row, source object) {
	t.Helper()
	for key, want := range source {
		got, exists := row[key]
		if !exists && want == "" {
			continue
		}
		if !exists || got != want {
			t.Fatal("工资预览字段与原单不符", key, got, want)
		}
	}
}

// checkPayrollRowKeys 拒绝未约定字段，并限制省略默认字段后的最大字段数。
func checkPayrollRowKeys(t *testing.T, row, source object) {
	t.Helper()
	if len(row) > len(source)+2 {
		t.Fatal("工资预览行字段数量错误", len(row))
	}
	for key := range row {
		_, known := source[key]
		if !known && key != "digest" && key != "nonPayable" {
			t.Fatal("工资预览包含未约定字段", key)
		}
	}
}

// requirePayrollRowDigest 要求行摘要始终存在且为受控小写十六进制。
func requirePayrollRowDigest(t *testing.T, row object) {
	t.Helper()
	digest, ok := row["digest"].(string)
	decoded, err := hex.DecodeString(digest)
	if !ok || err != nil || len(decoded) != 32 || digest != strings.ToLower(digest) {
		t.Fatal("行摘要未覆盖为受控摘要格式")
	}
}

// checkPayrollPaging 核对翻页快照、筛选冲突和分页边界。
func checkPayrollPaging(t *testing.T, a *approvalEnv, spec object) {
	t.Helper()
	q := payrollQuery(spec)
	q["page"], q["size"] = 1, 1
	first := payrollPreview(t, a.reader, q, 200)
	q["page"] = 2
	payrollPreview(t, a.reader, q, 409)
	q["snapshot"] = first["snapshot"]
	second := payrollPreview(t, a.reader, q, 200)
	if sizeOf(second["items"]) != 0 || second["rows"] != float64(1) {
		t.Fatal("快照第二页重复或丢失总计")
	}
	// 同一快照不能更换筛选。
	q = payrollQuery(spec)
	q["snapshot"], q["company"] = first["snapshot"], "co2"
	payrollPreview(t, a.reader, q, 409)
	checkPayrollDefaultPages(t, a, spec, first)
	checkPayrollPageLimits(t, a, spec)
}

// checkPayrollDefaultPages 核对页码省略和零值都返回第一页。
func checkPayrollDefaultPages(t *testing.T, a *approvalEnv, spec, first object) {
	t.Helper()
	want := oneRoster(t, first)["digest"]
	// 分别构造省略页码和显式零页码的请求。
	for _, page := range []any{nil, 0} {
		q := payrollQuery(spec)
		q["size"] = 1
		if page != nil {
			q["page"] = page
		}
		reply := payrollPreview(t, a.reader, q, 200)
		if oneRoster(t, reply)["digest"] != want {
			t.Fatal("缺省页码未返回第一页", page)
		}
	}
}

// checkPayrollPageLimits 核对页大小上限和非法负页码。
func checkPayrollPageLimits(t *testing.T, a *approvalEnv, spec object) {
	t.Helper()
	q := payrollQuery(spec)
	q["size"] = 101
	payrollPreview(t, a.reader, q, 400)
	q = payrollQuery(spec)
	q["page"] = -1
	payrollPreview(t, a.reader, q, 400)
}

// checkPayrollEmpty 空集接纳省略的零值，只允许空行、不可采用结论和非空快照。
func checkPayrollEmpty(t *testing.T, a *approvalEnv, spec object) {
	t.Helper()
	q := payrollQuery(spec)
	q["payGroup"] = "other"
	reply := payrollPreview(t, a.reader, q, 200)
	for _, key := range []string{"people", "employments", "segments", "payable", "rows"} {
		if reply[key] != nil && reply[key] != float64(0) {
			t.Fatal("空集统计不为零", key, reply[key])
		}
	}
	// 空行、零计数及不可采用结论按默认值规则核对。
	if sizeOf(reply["items"]) != 0 || reply["eligible"] != nil && reply["eligible"] != false {
		t.Fatal("空集出现记录或可采用结论")
	}
	// 空集也必须签发非空快照，供后续翻页和权限复验。
	if snapshot, ok := reply["snapshot"].(string); !ok || snapshot == "" {
		t.Fatal("空集快照缺失或为空")
	}
}

// testPayrollIssues 复用一组登录递进制造异常，并逐项保留问题码断言。
func testPayrollIssues(t *testing.T) {
	a, spec := livePayrollRoster(t)
	blockPayrollMissingVersion(t, a)
	requirePayrollIssue(t, a, payrollNextMonthQuery(t, spec), "MISSING_VERSION")
	blockPayrollPending(t, a)
	requirePayrollIssue(t, a, payrollQuery(spec), "PENDING")
	blockPayrollOverlap(t, a)
	requirePayrollIssue(t, a, payrollQuery(spec), "OVERLAP")
	blockPayrollCostUnbalanced(t, a)
	requirePayrollIssue(t, a, payrollNextMonthQuery(t, spec), "COST_UNBALANCED")
}

// payrollNextMonthQuery 使用入职次月，避免月末入职使月内片只剩一天。
func payrollNextMonthQuery(t *testing.T, spec object) object {
	t.Helper()
	q := payrollQuery(spec)
	month, err := time.Parse("2006-01", q["month"].(string))
	ensure(t, err)
	q["month"] = month.AddDate(0, 1, 0).Format("2006-01")
	return q
}

// blockPayrollMissingVersion 将工资组依据截止到入职次日。
func blockPayrollMissingVersion(t *testing.T, a *approvalEnv) {
	t.Helper()
	ctx := viewer.NewSystemViewerContext(t.Context())
	basis := a.db.Client.HcmPerBasis.Query().Where(hcmperbasis.Kind("PAY_GROUP")).OnlyX(ctx)
	a.db.Client.HcmPerBasis.UpdateOne(basis).SetValidUntil(basis.ValidFrom.AddDate(0, 0, 1)).ExecX(ctx)
}

// blockPayrollPending 将原修订改为待核，并同步设置当前审批步骤。
func blockPayrollPending(t *testing.T, a *approvalEnv) {
	t.Helper()
	ctx := viewer.NewSystemViewerContext(t.Context())
	segment := a.db.Client.HcmPerSegment.Query().OnlyX(ctx)
	revision := a.db.Client.HcmRevision.GetX(ctx, segment.RevisionID)
	a.db.Client.HcmRevision.UpdateOne(revision).SetApprovalState("PENDING").SetCurrentStep(1).ExecX(ctx)
}

// blockPayrollOverlap 增加同雇佣同份额的重叠兼职。
func blockPayrollOverlap(t *testing.T, a *approvalEnv) {
	t.Helper()
	ctx := viewer.NewSystemViewerContext(t.Context())
	row := a.db.Client.HcmPerSegment.Query().OnlyX(ctx)
	// 数据库允许兼职历史，业务预览必须识别同份额重叠。
	a.db.Client.HcmPerSegment.Create().SetTenantID(row.TenantID).SetValidFrom(row.ValidFrom).SetNillableValidUntil(row.ValidUntil).
		SetOriginBookID(row.OriginBookID).SetRevisionID(row.RevisionID).SetSegmentNo(row.SegmentNo + "-overlap").
		SetEmploymentID(row.EmploymentID).SetKind("PART_TIME").SetOrgID(row.OrgID).SetWorksiteKey(row.WorksiteKey).
		SetSiteZone(row.SiteZone).SetPositionKey(row.PositionKey).SetShareKey(row.ShareKey).SetFte(row.Fte).
		SetQuotaKey(row.QuotaKey).SetOccupancyKey(row.OccupancyKey).SetPayGroup(row.PayGroup).
		SetPayorKey(row.PayorKey).SetCurrency(row.Currency).SetProofRef(row.ProofRef).ExecX(ctx)
}

// blockPayrollCostUnbalanced 增加同成本依据在月内重复生效的记录。
func blockPayrollCostUnbalanced(t *testing.T, a *approvalEnv) {
	t.Helper()
	ctx := viewer.NewSystemViewerContext(t.Context())
	row := a.db.Client.HcmPerBasis.Query().Where(hcmperbasis.Kind("COST")).OnlyX(ctx)
	a.db.Client.HcmPerBasis.Create().SetTenantID(row.TenantID).SetValidFrom(row.ValidFrom.AddDate(0, 0, 1)).
		SetNillableValidUntil(row.ValidUntil).SetOriginBookID(row.OriginBookID).SetRevisionID(row.RevisionID).
		SetSegmentID(row.SegmentID).SetKind(row.Kind).SetSourceKey(row.SourceKey).SetObjectKey(row.ObjectKey).
		SetSourceVersion(row.SourceVersion).SetEvidence(row.Evidence).SetFacts(row.Facts).SetDigest(row.Digest).ExecX(ctx)
}

// requirePayrollIssue 核对受控问题、不可采用结论及行级不可计薪标记。
func requirePayrollIssue(t *testing.T, a *approvalEnv, q object, want string) {
	t.Helper()
	reply := payrollPreview(t, a.reader, q, 200)
	codes := payrollIssueCodes(t, reply)
	if (reply["eligible"] != nil && reply["eligible"] != false) || !slices.Contains(codes, want) {
		t.Fatal("缺少预期阻断问题", want, codes, reply["eligible"])
	}
	// 获权行可以展示，但存在任何阻断时均不得标为可计薪。
	items, _ := reply["items"].([]any)
	for _, value := range items {
		if value.(object)["nonPayable"] != true {
			t.Fatal("阻断行仍被标记为可计薪")
		}
	}
}

// payrollIssueCodes 只接受约定的大写下划线受控问题代码。
func payrollIssueCodes(t *testing.T, reply object) []string {
	t.Helper()
	values, ok := reply["issues"].([]any)
	if !ok {
		t.Fatal("问题清单缺失或类型错误")
	}
	// 只收集约定的大写下划线代码，其余一律视为契约破坏。
	codes := make([]string, 0, len(values))
	allowed := []string{"MISSING_VERSION", "PENDING", "OVERLAP", "COST_UNBALANCED"}
	for _, value := range values {
		code, ok := value.(string)
		if !ok || !slices.Contains(allowed, code) {
			t.Fatal("返回非受控问题代码", value)
		}
		// 受控代码按响应顺序保留，供调用方核对预期阻断。
		codes = append(codes, code)
	}
	return codes
}
