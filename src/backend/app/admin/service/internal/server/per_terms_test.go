// 转正与晋级只接续指定雇佣的状态，实际登录、原单审批与回执逐一回查。
package server_test

import (
	"bytes"
	"crypto/rand"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
	// 隔离环境只允许合成账号。
	"go-wind-admin/app/admin/service/internal/data/ent/user"
	"go-wind-admin/pkg/entgo/viewer"
)

const termPath = "enterprise-personnel/terms/"

// termItems 入职资格、一般异动、调薪发起与审批分别授予。
func termItems(items []object) []object {
	items = rosterItems(items)
	stores := items[0]["objects"]
	for _, action := range []string{"regularize", "promote", "pay_change", "term_approve"} {
		fields := object{"employmentNo": []string{"read"}, "effectiveOn": []string{"read"}, "term": []string{"write"}}
		profile := object{"fields": fields, "states": []string{"DRAFT"}, "flow": "submit", "node": "submit"}
		if action == "term_approve" {
			fields["term"] = []string{"read"}
			profile = approvalProfile("approve", fields)
		}
		// 该测试目录只包含指定门店。
		items = append(items, object{"id": "per." + action, "resource": "personnel", "action": action, "name": "异动" + action, "objects": stores, "profile": profile})
	}
	return items
}

// termEnv 核准人员只在一店，审批人独立登录。
type termEnv struct {
	*approvalEnv
	day    time.Time // 账套当日
	job    string    // 已核准的目标雇佣
	userID uint32    // 实际办理人的平台账号
}

// termsSetup 先建立前一日入职，今天不会自动转正。
func termsSetup(t *testing.T) *termEnv {
	t.Helper()
	return setupTermCatalog(t, termItems)
}

// setupTermCatalog 复用昨日实际入职和业务日，允许按表单隔离测试权限。
func setupTermCatalog(t *testing.T, catalog func([]object) []object) *termEnv {
	t.Helper()
	return prepareTermCatalog(t, catalog).priorJob(t)
}

// prepareTermCatalog 先核实业务日和授权，以便在入职时构造真实的固定期限样本。
func prepareTermCatalog(t *testing.T, catalog func([]object) []object) *termEnv {
	t.Helper()
	a := approvalAt(t, catalog, "4001")
	loc, err := time.LoadLocation(a.book.TimeZone)
	ensure(t, err)
	day, err := time.Parse(time.DateOnly, time.Now().In(loc).Format(time.DateOnly))
	ensure(t, err)
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	id := db.User.Query().Where(user.Username(a.reader.login["username"].(string))).OnlyIDX(ctx)
	for _, action := range []string{"roster", "regularize", "promote"} {
		perDirect(t, a.fixture, id, action)
	}
	perDirect(t, a.fixture, a.account, "term_approve")
	return &termEnv{a, day, "", id}
}

// priorJob 核对上一业务日实际生效结果。
func (a *termEnv) priorJob(t *testing.T) *termEnv {
	t.Helper()
	priorRosterSample(t, a.approvalEnv, a.day.AddDate(0, 0, -1))
	a.job = a.db.Client.HcmPerEmployment.Query().OnlyX(viewer.NewSystemViewerContext(t.Context())).EmploymentNo
	return a
}

// publishTerms 批准同店异动规则，不允许借用入职表单规则。
func (a *termEnv) publishTerms(t *testing.T) {
	t.Helper()
	q := approvalRule(t, a.matchEnv, object{"mode": "PERSON", "personKey": "m2"})
	q["change"].(object)["reason"] = "异动独立批准"
	a.call(t, termPath+"publish", q, 200)
}

// termSource 已核准的属性引用只从可信原件取。
func (a *termEnv) termSource(t *testing.T, axis, value string, offset int) object {
	t.Helper()
	day := a.day.AddDate(0, 0, offset).Format(time.DateOnly)
	key := "change-" + rand.Text()
	spec := object{"bookId": fmt.Sprint(a.book.ID), "company": "co1", "employmentNo": a.job, "store": a.store, "axis": axis,
		"effectiveOn": day, "value": value, "service": "PER_TERM", "authority": "LOCAL", "owner": "term-office"}
	if axis == "PAY_BASIS" && value != "" {
		spec["approval"] = "verified-pay-2"
	}
	a.policy(t, "APPROVAL", "term-"+key, spec)
	return object{"objectId": "a", "axis": axis, "effectiveOn": day, "sourceKey": key, "sourceVersion": "1", "requestId": rand.Text()}
}

// allowPeriod 与来源审批分离的锁期、后续变更核对。
func (a *termEnv) allowPeriod(t *testing.T, locked, next string) {
	t.Helper()
	a.policy(t, "APPROVAL", "term-period-"+a.job, object{"bookId": fmt.Sprint(a.book.ID), "employmentNo": a.job,
		"company": "co1", "lockedThrough": locked, "scheduledFrom": next, "reviewed": true})
}

// termHTTP 原接口不存在时也能核对真实路由状态码。
func termHTTP(t *testing.T, f *fixture, in object) int {
	t.Helper()
	return personnelHTTPCode(t, f, termPath+"create", in)
}

// personnelHTTPCode 未注册时保留 HTTP 原状态，避免先解码错误页。
func personnelHTTPCode(t *testing.T, f *fixture, path string, in object) int {
	t.Helper()
	body, err := json.Marshal(in)
	ensure(t, err)
	r := httptest.NewRequest(http.MethodPost, "/admin/v1/"+path, bytes.NewReader(body))
	r.Header.Set("Authorization", "Bearer "+f.token)
	r.Header.Set("Content-Type", "application/json")
	result := httptest.NewRecorder()
	f.http.ServeHTTP(result, r)
	return result.Code
}

// termApproved 表单仅在独立审批准许后才生成到期指令。
func (a *termEnv) termApproved(t *testing.T, q object) object {
	t.Helper()
	row := a.reader.call(t, termPath+"create", q, 200)
	saved := a.reader.call(t, termPath+"create", q, 200)
	if row["caseId"] != saved["caseId"] || row["state"] != "DRAFT" {
		t.Fatal("草稿受理重复")
	}
	out := approvalConfirm(t, a.reader, approvalAction(row, "SUBMIT"))
	a.reader.call(t, approvalPath+"preview", approvalAction(out, "APPROVE"), 403)
	return approvalConfirm(t, a.checker, approvalAction(out, "APPROVE"))
}

// TestPERTermsRegularize 即使已到期也要批准并执行，按日回查边界。
func TestPERTermsRegularize(t *testing.T) {
	a := termsSetup(t)
	a.allowPeriod(t, "", "")
	q := a.termSource(t, "STATUS", "REGULAR", 0)
	if code := termHTTP(t, a.checker, q); code != 403 {
		t.Fatal("独立审批人无发起资格，预期403，实际", code)
	}
	a.publishTerms(t)
	out := a.termApproved(t, q)
	a.statusAt(t, 0, "PROBATION")
	if got := approvalConfirm(t, a.reader, entryAction(out, "DISPATCH")); got["execution"] != "APPLIED" {
		t.Fatal("转正未生效", got["execution"], got["issue"])
	}
	// 状态变化不产生新任职。
	a.statusAt(t, -1, "PROBATION")
	a.statusAt(t, 0, "REGULAR")
	a.checkCounts(t, 2, 0)
}

// statusAt 只核对指定雇佣。
func (a *termEnv) statusAt(t *testing.T, offset int, status string) {
	t.Helper()
	q := object{"day": a.day.AddDate(0, 0, offset).Format(time.DateOnly), "employmentNo": a.job}
	if oneRoster(t, rosterQuery(t, a.reader, q))["status"] != status {
		t.Fatal("观察日状态不符", offset)
	}
}

// checkCounts 待遇及职级不得复制雇佣、岗位或实占。
func (a *termEnv) checkCounts(t *testing.T, terms, handoffs int) {
	t.Helper()
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	if db.HcmPerEmployment.Query().CountX(ctx) != 1 || db.HcmPerSegment.Query().CountX(ctx) != 1 || db.HcmPerSeat.Query().CountX(ctx) != 1 {
		t.Fatal("重复雇佣、任职或实占")
	}
	if db.HcmPerTerm.Query().CountX(ctx) != terms || db.HcmPerHandoff.Query().CountX(ctx) != handoffs {
		t.Fatal("属性或交接数量不符")
	}
}
