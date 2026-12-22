package server_test

import (
	"go-wind-admin/app/admin/service/internal/data/ent/hcmevent"
	"go-wind-admin/pkg/entgo/viewer"
	"testing"
	"time"
)

// monthlyFixture 为乙店核准考勤两项，另有工资事项但本次不授予。
func monthlyFixture(t *testing.T) *fixture {
	t.Helper()
	f := enterpriseFixture(t)
	c := allocationCase{fixture: f}
	c.source = c.storeCatalog(t)
	items := c.source["items"].([]object)
	view := object{"id": "attendance.view", "name": "考勤查看", "resource": "attendance", "action": "view", "objects": items[0]["objects"]}
	profile := object{"fields": object{"card": []string{"masked"}}, "states": []string{"OPEN"}, "flow": "review", "node": "check"}
	check := object{"id": "attendance.check", "name": "考勤异常核对", "resource": "attendance", "action": "check", "objects": items[0]["objects"], "profile": profile}
	money := object{"id": "salary.view", "name": "工资查看", "resource": "salary", "action": "view", "objects": items[0]["objects"]}
	c.source["items"] = append(items, view, check, money)
	c.publish(t)
	monthlyCases(t, f)
	return f
}

// monthlyCases 同门店、同一核对动作的字段、状态和制单人分别限权。
func monthlyCases(t *testing.T, f *fixture) {
	t.Helper()
	review := func(id, maker, use string) object {
		return object{"id": id, "itemId": "attendance.check", "objectId": "b", "title": "复核", "state": "OPEN", "fields": object{"card": []string{use}},
			"maker": maker, "flow": "review", "node": "check", "text": "核对尾号"}
	}
	directFile(t, f, object{"id": "east", "itemId": "attendance.view", "objectId": "b", "title": "乙店考勤", "text": "乙店已核"},
		object{"id": "west", "itemId": "attendance.view", "objectId": "a", "title": "甲店考勤", "text": "甲店已核"},
		object{"id": "money", "itemId": "salary.view", "objectId": "b", "title": "乙店工资", "text": "受限"},
		review("review", "other", "masked"), review("self", "m1", "masked"), review("raw", "other", "raw"))
}

// monthlyGrant 生效与到期时刻逐项模拟，业务日另按账套日历核实。
func monthlyGrant(t *testing.T, f *fixture, id any, item string) {
	t.Helper()
	q := directRequest(t, f, id, "GRANT")
	now := time.Now().UTC()
	end := now.AddDate(0, 1, 0)
	q["until"], q["dateTo"] = end.Format(time.RFC3339), end.Add(24*time.Hour).Format(time.DateOnly)
	q["objectId"], q["itemId"] = "b", item
	directCommit(t, f, q)
}

// TestDirectMonth 没有角色也能在指定门店核对考勤，模拟和真实访问逐一对照。
func TestDirectMonth(t *testing.T) {
	f := monthlyFixture(t)
	id, login := bindEditor(t, f)
	monthlyGrant(t, f, id, "attendance.view")
	monthlyGrant(t, f, id, "attendance.check")
	staff := directLogin(t, f, login)
	profileCount(t, staff, 2)
	for _, v := range []string{"east", "review", "west", "self", "raw", "money"} {
		ok := v == "east" || v == "review"
		directSim(t, f, object{"userId": id, "caseId": v}, ok)
		status := 403
		if ok {
			status = 200
		}
		staff.call(t, accessRoot+"use", object{"caseId": v}, status)
	}
	checkSimulationAudit(t, f)
}

// checkSimulationAudit 操作者必须为管理员，查询不产生额外直授或任务。
func checkSimulationAudit(t *testing.T, f *fixture) {
	t.Helper()
	ctx := viewer.NewSystemViewerContext(t.Context())
	db := f.db.Client
	events := db.HcmEvent.Query().Where(hcmevent.EventCode("ACCESS_SIMULATE")).AllX(ctx)
	if len(events) != 6 || db.HcmDirectGrant.Query().CountX(ctx) != 2 || db.HcmTask.Query().ExistX(ctx) {
		t.Fatal("查询审计或业务副作用异常")
	}
	if events[0].ActorKey == "" {
		t.Fatal("未保留模拟人")
	}
}

// TestDirectBoundary 模拟核对将来的起点、截止和预约撤回的准确边界。
func TestDirectBoundary(t *testing.T) {
	f := monthlyFixture(t)
	id, _ := bindEditor(t, f)
	q := directRequest(t, f, id, "GRANT")
	now := time.Now().UTC().Truncate(time.Second)
	start, end := now.Add(time.Minute), now.Add(5*time.Minute)
	q["itemId"], q["objectId"], q["from"] = "attendance.view", "b", start.Format(time.RFC3339)
	r := directCommit(t, f, q)
	at := func(tick time.Time, want bool) {
		directSim(t, f, object{"userId": id, "caseId": "east", "at": tick.Format(time.RFC3339Nano)}, want)
	}
	at(start.Add(-time.Microsecond), false)
	at(start, true)
	revoke := directRequest(t, f, id, "REVOKE")
	revoke["recordId"], revoke["recordVersion"], revoke["from"] = r["id"], r["version"], end.Format(time.RFC3339)
	directCommit(t, f, revoke)
	at(end.Add(-time.Microsecond), true)
	at(end, false)
}
