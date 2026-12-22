package server_test

import (
	"encoding/base64"
	"fmt"
	"go-wind-admin/pkg/entgo/viewer"
	"testing"
	"time"
)

// profileFixture 独立核准导出项，不允许从查看事项借用导出能力。
func profileFixture(t *testing.T) *fixture {
	t.Helper()
	f := enterpriseFixture(t)
	c := allocationCase{fixture: f}
	c.source = c.storeCatalog(t)
	items := c.source["items"].([]object)
	fields := object{"card": []string{"export"}}
	profile := object{"fields": fields, "states": []string{"OPEN"}}
	download := object{"id": "export.download", "name": "下载核对单", "resource": "export", "action": "download", "profile": profile, "objects": items[0]["objects"]}
	c.source["items"] = append(items, download)
	c.publish(t)
	directFile(t, f, object{"id": "view1", "itemId": "view", "objectId": "a", "title": "一店查看", "text": "合成一店"},
		object{"id": "view2", "itemId": "view", "objectId": "b", "title": "二店查看", "text": "合成二店"},
		object{"id": "file", "itemId": "export.download", "objectId": "a", "title": "下载", "state": "OPEN", "fields": fields, "filename": "demo.txt", "text": "合成核对单"},
		object{"id": "raw", "itemId": "export.download", "objectId": "a", "title": "原值", "state": "OPEN", "fields": object{"card": []string{"export", "raw"}}, "filename": "extra.txt", "text": "不可读"})
	return f
}

// profileUser 两位店长共用角色，分别在不同门店生效。
func profileUser(t *testing.T, f *fixture, role uint32, store, person string) (any, *fixture) {
	t.Helper()
	input := editorInput(t, f)
	input["personKey"] = person
	input["allocations"] = []object{editorAllocation(role, store)}
	data := input["directory"].(object)["data"].(object)
	data["username"] = "profile_" + store
	f.call(t, editorPath+"/preview", input, 200)
	id := f.call(t, editorPath+"/apply", input, 200)["id"]
	login := object{"username": data["username"], "password": data["password"], "grant_type": "password"}
	return id, directLogin(t, f, login)
}

// profileCount 仅计算实际可办的案例。
func profileCount(t *testing.T, a *fixture, n int) {
	t.Helper()
	mine := a.call(t, accessRoot+"mine", nil, 200)
	if sizeOf(mine["cases"]) != n || fmt.Sprint(mine["total"]) != fmt.Sprint(n) {
		t.Fatalf("应有 %d 个案例，实际 %v", n, mine)
	}
}

// TestDirectRole 同一角色下的两位负责人各自独立，直授和适用拒绝也不修改其他人的上限。
func TestDirectRole(t *testing.T) {
	f := profileFixture(t)
	catalog(t, f, "scope")
	role := enterpriseMemberRole(t, f)
	id, a := profileUser(t, f, role, "a", "m1")
	_, b := profileUser(t, f, role, "b", "m2")
	profileCount(t, a, 1)
	b.call(t, accessRoot+"use", object{"caseId": "view1"}, 403)
	q := directRequest(t, f, id, "GRANT")
	q["objectId"] = "b"
	directCommit(t, f, q)
	profileCount(t, a, 2)
	directCommit(t, f, directRequest(t, f, id, "DENY"))
	profileCount(t, a, 1)
	profileCount(t, b, 1)
	a.call(t, accessRoot+"use", object{"caseId": "view1"}, 403)
	a.call(t, accessRoot+"use", object{"caseId": "view2"}, 200)
	d := f.call(t, accessRoot+"simulate", object{"userId": id, "caseId": "view1"}, 200)
	if d["reason"] != "EXPLICIT_DENY" {
		t.Fatal("拒绝来源不明确", d)
	}
}

// TestDirectDownload 同一已登录账号持有普通查看权，仍须单独核对每个下载字段及其用途。
func TestDirectDownload(t *testing.T) {
	f := profileFixture(t)
	id, login := bindEditor(t, f)
	directCommit(t, f, directRequest(t, f, id, "GRANT"))
	a := directLogin(t, f, login)
	file := object{"caseId": "file"}
	a.call(t, accessRoot+"use", file, 403)
	q := directRequest(t, f, id, "GRANT")
	q["itemId"] = "export.download"
	r := directCommit(t, f, q)
	directSim(t, f, object{"userId": id, "caseId": "file"}, true)
	profileCount(t, a, 2)
	downloadContent(t, a)
	revoke := directRequest(t, f, id, "REVOKE")
	revoke["recordId"], revoke["recordVersion"] = r["id"], r["version"]
	directCommit(t, f, revoke)
	a.call(t, accessRoot+"use", file, 403)
	profileCount(t, a, 1)
}

// downloadContent 不从模拟结果取文件，真实返回须为授权文件字节。
func downloadContent(t *testing.T, a *fixture) {
	t.Helper()
	a.call(t, accessRoot+"use", object{"caseId": "raw"}, 403)
	out := a.call(t, accessRoot+"use", object{"caseId": "file"}, 200)
	data, err := base64.StdEncoding.DecodeString(fmt.Sprint(out["content"]))
	if err != nil || string(data) != "合成核对单" || out["filename"] != "demo.txt" {
		t.Fatal("文件内容与授权不符")
	}
}

// TestDirectAudit 事件写入失败后不得留残件，原申请可重试，旧申请不得覆盖新版本。
func TestDirectAudit(t *testing.T) {
	f := templateFixture(t)
	id, _ := bindEditor(t, f)
	q := directRequest(t, f, id, "GRANT")
	stale := directRequest(t, f, id, "DENY")
	f.call(t, accessRoot+"preview", q, 200)
	f.call(t, accessRoot+"preview", stale, 200)
	c := allocationCase{fixture: f}
	c.failFirstEvent()
	f.call(t, accessRoot+"apply", q, 503)
	ctx := viewer.NewSystemViewerContext(t.Context())
	if f.db.Client.HcmDirectGrant.Query().ExistX(ctx) {
		t.Fatal("回滚后仍有授予")
	}
	f.call(t, accessRoot+"apply", q, 200)
	f.call(t, accessRoot+"apply", stale, 409)
	q["until"] = time.Now().UTC().Add(time.Hour).Format(time.RFC3339)
	f.call(t, accessRoot+"apply", q, 409)
}
