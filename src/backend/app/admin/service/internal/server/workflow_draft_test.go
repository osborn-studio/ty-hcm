package server_test

import (
	"crypto/rand"
	"fmt"
	"testing"
)

// workAccount 与管理员使用不同会话，所有办理资格通过既有授权接口取得。
func workAccount(t *testing.T, x *orgFixture, key string, actions ...string) (any, *fixture) {
	t.Helper()
	in := editorInput(t, x.fixture)
	in["personKey"] = key
	data := in["directory"].(object)["data"].(object)
	data["username"] = "worker_" + key
	x.call(t, editorPath+"/preview", in, 200)
	id := x.call(t, editorPath+"/apply", in, 200)["id"]
	for _, a := range actions {
		workGrant(t, x, id, a)
	}
	login := object{"username": data["username"], "password": data["password"], "grant_type": "password"}
	return id, directLogin(t, x.fixture, login)
}

// workGrant 授权明确指向品牌甲，不能扩散到其他组织。
func workGrant(t *testing.T, x *orgFixture, id any, action string) object {
	t.Helper()
	q := directRequest(t, x.fixture, id, "GRANT")
	q["itemId"], q["objectId"] = "org."+action, "brand"
	return directCommit(t, x.fixture, q)
}

// workDraft 仅提交组织数据，用户不能伪造来源编号。
func workDraft(x *orgFixture) object {
	org := x.create("新门店", "A02")
	delete(org, "approvalId")
	form := object{"business": "CREATE", "objectId": "brand", "organization": org}
	return object{"action": "SAVE", "form": form, "requestKey": rand.Text()}
}

// workAction 对每个动作使用独立请求号与当前版本。
func workAction(item object, action string) object {
	return object{"requestKey": rand.Text(), "action": action, "caseId": item["caseId"], "revision": item["revision"], "version": item["version"]}
}

// TestWorkflowDraft 缺件可暂存，不得派发或允许其他账号越权看到。
func TestWorkflowDraft(t *testing.T) {
	x := workScenario(t)
	catalog(t, x.fixture, "work")
	_, a := workAccount(t, x, "m1", "create", "submit")
	if sizeOf(a.call(t, workflowRoot+"desk", nil, 200)["forms"]) != 1 {
		t.Fatal("可用表单有误")
	}
	q := workDraft(x)
	path := workflowRoot + "change"
	first := a.call(t, path, q, 200)
	if first["state"] != "DRAFT" || a.call(t, path, q, 200)["caseId"] != first["caseId"] {
		t.Fatal("草稿去重失败")
	}
	url := fmt.Sprint(workflowRoot, "detail?caseId=", first["caseId"])
	x.call(t, url, nil, 403)
	a.call(t, url, nil, 200)
	draftMissing(t, a, first, path)
}

// draftMissing 提交缺件时不得产生待办。
func draftMissing(t *testing.T, a *fixture, first object, path string) {
	t.Helper()
	submit := workAction(first, "SUBMIT")
	if sizeOf(a.call(t, workflowRoot+"preview", submit, 200)["missing"]) == 0 {
		t.Fatal("未识别缺件")
	}
	a.call(t, path, submit, 400)
	if sizeOf(a.call(t, workflowRoot+"desk?tab=pending", nil, 200)["items"]) != 0 {
		t.Fatal("草稿生成待办")
	}

}
