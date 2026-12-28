// 走真实 Holo 开户、选账、个人授予、访问及撤销接口。
package server_test

import (
	"crypto/rand"
	"encoding/json"
	"fmt"
	"go-wind-admin/pkg/entgo/viewer"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// accessFixtureDay 用真实账套日历生成原单的业务日期，与角色授权的业务日期一致。
func accessFixtureDay(t *testing.T, at time.Time, zone string) string {
	t.Helper()
	loc, err := time.LoadLocation(zone)
	ensure(t, err)
	return at.In(loc).Format(time.DateOnly)
}

// directFile 审核对象的原值仅存在于隔离服务端文件。
func directFile(t *testing.T, f *fixture, rows ...object) {
	t.Helper()
	book := f.db.Client.HcmBook.Query().OnlyX(viewer.NewSystemViewerContext(t.Context()))
	day := accessFixtureDay(t, time.Now(), book.TimeZone)
	for _, v := range rows {
		v["tenantId"] = book.TenantID
		v["bookId"] = fmt.Sprint(book.ID)
		v["day"] = day
	}
	b, err := json.Marshal(rows)
	ensure(t, err)
	path := filepath.Join(t.TempDir(), "access.json")
	ensure(t, os.WriteFile(path, b, 0600))
	t.Setenv("PLAT_ACCESS_CASE_FILE", path)
}

// directRequest 仅携带权限详情里可见的版本。
func directRequest(t *testing.T, f *fixture, id any, action string) object {
	t.Helper()
	p := f.call(t, fmt.Sprint(accessRoot, "panel?userId=", id), nil, 200)
	q := object{"action": action, "userId": id, "reason": "支援一店", "revision": p["revision"], "guardVersion": p["guardVersion"], "requestKey": rand.Text()}
	if action != "REVOKE" {
		now := companyNow(t)
		q["itemId"], q["objectId"] = "view", "a"
		q["until"] = now.UTC().Add(24 * time.Hour).Format(time.RFC3339)
		// 观察日可按 UTC 或账套日指定，授权时刻仍只持续一天。
		q["dateFrom"], q["dateTo"] = directDays(now)
	}
	return q
}

// directDays 同一时刻分别取两个日历的昨天和后天，保留早端和晚端。
func directDays(local time.Time) (string, string) {
	utc := local.UTC()
	from := min(local.AddDate(0, 0, -1).Format(time.DateOnly), utc.AddDate(0, 0, -1).Format(time.DateOnly))
	to := max(local.AddDate(0, 0, 2).Format(time.DateOnly), utc.AddDate(0, 0, 2).Format(time.DateOnly))
	return from, to
}

// TestDirectDays 上海刚跨日时，仍能办理 UTC 昨日和上海后天。
func TestDirectDays(t *testing.T) {
	zone := companyNow(t).Location()
	edge := time.Date(2026, 12, 31, 16, 0, 0, 0, time.UTC)
	from, to := directDays(edge.In(zone))
	if from != "2026-12-30" || to != "2027-01-03" {
		t.Fatal("跨年授权范围错误", from, to)
	}
	// 两个日历仍同日时不额外扩展。
	from, to = directDays(edge.Add(-time.Second).In(zone))
	if from != "2026-12-30" || to != "2027-01-02" {
		t.Fatal("同日授权范围错误", from, to)
	}
}

// directCommit 必须有预览且不会因确认重试重复授予。
func directCommit(t *testing.T, f *fixture, q object) object {
	t.Helper()
	f.call(t, accessRoot+"apply", q, 409)
	f.call(t, accessRoot+"preview", q, 200)
	r := f.call(t, accessRoot+"apply", q, 200)
	if r["id"] == nil || f.call(t, accessRoot+"apply", q, 200)["id"] != r["id"] {
		t.Fatal("重复受理")
	}
	return r
}

// directSim 核对模拟的审计编号和判定，不应携带敏感字段。
func directSim(t *testing.T, f *fixture, q object, want bool) {
	t.Helper()
	d := f.call(t, accessRoot+"simulate", q, 200)
	if (d["allowed"] == true) != want || d["auditId"] == nil || d["text"] != nil || d["content"] != nil {
		t.Fatalf("模拟不符 %v", d)
	}
}

// TestDirectFlow 经办人无法代替用户使用授予，旧页签不得在撤销后继续读取。
func TestDirectFlow(t *testing.T) {
	f := templateFixture(t)
	id, login := bindEditor(t, f)
	directFile(t, f, object{"id": "a1", "itemId": "view", "objectId": "a", "title": "一店排班", "text": "合成一店"}, object{"id": "b1", "itemId": "view", "objectId": "b", "title": "二店排班", "text": "合成二店"})
	sim := object{"userId": id, "caseId": "a1"}
	directSim(t, f, sim, false)
	q := directRequest(t, f, id, "GRANT")
	r := directCommit(t, f, q)
	directSim(t, f, sim, true)
	// 授权到期时即失效，真实登录仍按当前时刻核权。
	sim["at"] = q["until"]
	directSim(t, f, sim, false)
	actual := directLogin(t, f, login)
	directRead(t, actual, sim)
	// 撤销后再用原登录会话读取，确认旧页签不能沿用授权。
	revoke := directRequest(t, f, id, "REVOKE")
	revoke["recordId"], revoke["recordVersion"] = r["id"], r["version"]
	directCommit(t, f, revoke)
	delete(sim, "at")
	directSim(t, f, sim, false)
	actual.call(t, accessRoot+"use", object{"caseId": "a1"}, 403)
}

// directLogin 直授账号必须经真实登录取得可用账套。
func directLogin(t *testing.T, f *fixture, in object) *fixture {
	t.Helper()
	a := *f
	a.token = ""
	a.token = a.call(t, "login", in, 200)["access_token"].(string)
	return &a
}

// directRead 列表、单条查询和其他人的管理接口分别检查。
func directRead(t *testing.T, a *fixture, sim object) {
	t.Helper()
	a.call(t, accessRoot+"simulate", sim, 403)
	mine := a.call(t, accessRoot+"mine", nil, 200)
	if fmt.Sprint(mine["total"]) != "1" {
		t.Fatalf("列表越权 %v", mine)
	}
	a.call(t, accessRoot+"use", object{"caseId": "b1"}, 403)
	if a.call(t, accessRoot+"use", object{"caseId": "a1"}, 200)["text"] != "合成一店" {
		t.Fatal("授权不能读取")
	}
}
