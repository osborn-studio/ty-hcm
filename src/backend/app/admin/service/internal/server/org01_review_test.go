// 用户编辑只在核准的成员动作中返回逐项范围。
package server_test

import (
	"strings"
	"testing"
	"time"

	"go-wind-admin/pkg/entgo/viewer"
)

// TestORG01ReviewRevoke 撤回展示已有可编辑段，不得制造新的起止时间。
func TestORG01ReviewRevoke(t *testing.T) {
	f := profileFixture(t)
	id, _ := bindEditor(t, f)
	c := allocationCase{fixture: f, roleID: enterpriseMemberRole(t, f)}
	end := time.Now().UTC().Truncate(time.Second).Add(3 * time.Hour)
	setEditorCutoff(t, &c, id, end)
	in := editExisting(t, f, id)
	in["allocations"] = []object{{"action": "REVOKE", "roleId": c.roleID, "sourceVersion": "v1"}}
	impact := f.call(t, editorPath+"/preview", in, 200)["allocations"].([]any)[0].(object)
	r := impact["review"].(object)
	if r["action"] != "REVOKE" || r["beforeCount"] != float64(1) || sizeOf(r["beforeRows"]) != 1 || sizeOf(impact["before"]) != 1 {
		t.Fatal("撤回缺少原条件")
	}
	checkRevokedLine(t, impact, end, editorRead(t, f, id))
	f.call(t, editorPath+"/apply", in, 200)
}

// checkRevokedLine 旧段实际截止应早于申请截止，撤回后无期限。
func checkRevokedLine(t *testing.T, impact object, end time.Time, editor object) {
	r := impact["review"].(object)
	old := r["beforeRows"].([]any)[0].(object)
	from := editor["assignments"].([]any)[0].(object)["from"]
	if old["from"] != from || old["until"] != end.Add(-2*time.Hour).Format(time.RFC3339) || old["immediate"] == true || old["objectId"] != "a" {
		t.Fatal("原段时间或对象错误")
	}
	// 先验完整消息，再接纳省略的零及空数组。
	if r["afterCount"] != nil && r["afterCount"] != float64(0) || sizeOf(r["afterRows"])+sizeOf(impact["after"]) != 0 {
		t.Fatal("撤回后出现新条件")
	}
	for _, k := range []string{"from", "until"} {
		if impact[k] != nil && impact[k] != "" {
			t.Fatal("撤回附带新期限")
		}
	}
}

// TestORG01ReviewTimeZone 预览与确认之间仅改变账套时区，也应重新预览。
func TestORG01ReviewTimeZone(t *testing.T) {
	f := templateFixture(t)
	id, _ := bindEditor(t, f)
	rid := enterpriseMemberRole(t, f)
	in := editExisting(t, f, id)
	in["allocations"] = []object{editorAllocation(rid, "a")}
	f.call(t, editorPath+"/preview", in, 200)
	ctx := viewer.NewSystemViewerContext(t.Context())
	f.db.Client.HcmBook.Update().SetTimeZone("Asia/Taipei").ExecX(ctx)
	f.call(t, editorPath+"/apply", in, 409)
	if sizeOf(f.call(t, editorPath+"/preview", in, 200)["allocations"]) != 1 {
		t.Fatal("重新核对未恢复")
	}
	f.call(t, editorPath+"/apply", in, 200)
}

// TestORG01ReviewGroups 同名对象带括号数字，按事项、对象和组核对，不按文本匹配。
func TestORG01ReviewGroups(t *testing.T) {
	f := templateFixture(t)
	id, _ := bindEditor(t, f)
	c := allocationCase{fixture: f}
	c.source = c.storeCatalog(t)
	stores := c.source["items"].([]object)[0]["objects"].([]object)
	stores[0]["name"], stores[1]["name"] = "分店（12）", "分店（12）"
	stores[0]["group"], stores[1]["group"] = "计时工资组", "WG-02"
	c.publish(t)
	c.roleID = enterpriseMemberRole(t, f)
	other := templateRule()
	other["itemId"] = "review"
	f.approveTemplate(t, templateRequest(f.roleView(t, c.roleID), "EDIT", []object{templateRule(), other}))
	checkReviewGroups(t, &c, id, stores)
}

// checkReviewGroups 打乱输入，只从服务端核准目录确定行序。
func checkReviewGroups(t *testing.T, c *allocationCase, id any, stores []object) {
	in := editExisting(t, c.fixture, id)
	row := editorAllocation(c.roleID, "a")
	row["choices"] = []object{choice("review", "a"), choice("view", "b", "a")}
	in["allocations"] = []object{row}
	p := c.call(t, editorPath+"/preview", in, 200)["allocations"].([]any)[0].(object)
	r := p["review"].(object)
	if p["roleName"] != "排班核对员" || p["members"] != "1" || p["rules"] != "0" || p["tasks"] != "0" || r["roleId"] != float64(c.roleID) || r["afterCount"] != float64(3) || sizeOf(r["afterRows"]) != 3 || sizeOf(p["after"]) != 3 {
		t.Fatal("跨事项影响有遗漏")
	}
	checkGroupOrder(t, p, stores)
	// 同版本目录内容漂移仍须重核。
	stores[0]["name"] = "分店（21）"
	c.publish(t)
	c.call(t, editorPath+"/apply", in, 409)
}

// checkGroupOrder 同一对象跨事项有两行，不增补未选的另一个组。
func checkGroupOrder(t *testing.T, p object, stores []object) {
	lines := p["review"].(object)["afterRows"].([]any)
	for n, v := range lines {
		line := v.(object)
		item := []string{"view", "view", "review"}[n]
		name := []string{"排班查看", "排班查看", "排班复核"}[n]
		o := stores[n%2]
		text := name + " · 分店（12） [STORE/" + o["key"].(string) + "] · " + o["group"].(string) + " · 分配 确认时生效"
		if line["itemId"] != item || line["itemName"] != name || line["objectId"] != o["id"] || line["objectName"] != o["name"] || line["group"] != o["group"] || !strings.HasPrefix(p["after"].([]any)[n].(string), text) {
			t.Fatal("核准名称、组别或原文不符")
		}
	}
}

// TestORG01ReviewRebind 新建及换绑只带本次明确选择，旧账号的清退数单列。
func TestORG01ReviewRebind(t *testing.T) {
	f := templateFixture(t)
	catalog(t, f, "two")
	rid := enterpriseMemberRole(t, f)
	in, _ := soleLinkInput(t, f)
	if sizeOf(f.call(t, editorPath+"/preview", in, 200)["allocations"]) != 0 {
		t.Fatal("空操作造行")
	}
	in["allocations"] = []object{editorAllocation(rid, "a")}
	pick := in["allocations"].([]object)[0]["choices"].([]object)[0]
	day := time.Now().In(time.FixedZone("UTC+8", 28800)).Format(time.DateOnly)
	pick["dateFrom"], pick["dateTo"] = day, day
	checkIdentityLine(t, f.call(t, editorPath+"/preview", in, 200), "a", "0")
	// 跨秒确认不回传预览消息，业务日期显式固定，避免午夜并发边界。
	time.Sleep(time.Second)
	id := f.call(t, editorPath+"/apply", in, 200)["id"]
	verifyRebinding(t, f, id, rid)
}

// verifyRebinding 新绑定不复用前一个人的门店。
func verifyRebinding(t *testing.T, f *fixture, id any, rid uint32) {
	// 换人由两位管理员核对，收回的数量单列，之后再给新的人分工。
	if linkPerson(t, f, uint32(id.(float64)), "m2").Assignments != 1 {
		t.Fatal("换人没有单列收回的分工")
	}
	in := editExisting(t, f, id)
	in["allocations"] = []object{editorAllocation(rid, "b")}
	checkReviewLine(t, f.call(t, editorPath+"/preview", in, 200), "b")
	f.call(t, editorPath+"/apply", in, 200)
	checkLegacyImpact(t, f, rid, uint32(id.(float64)))
}

// checkIdentityLine 同时办理关联时，另外核对收回的分工数。
func checkIdentityLine(t *testing.T, p object, store, retired string) {
	checkReviewLine(t, p, store)
	if p["identity"].(object)["assignments"] != retired {
		t.Fatal("清退统计不符")
	}
}

// checkReviewLine 只在完整账套和动作下核空侧。
func checkReviewLine(t *testing.T, p object, store string) {
	r := p["allocations"].([]any)[0].(object)["review"].(object)
	ctx := r["context"].(object)
	if r["action"] != "ASSIGN" || r["sourceVersion"] != "v1" || ctx["bookId"] != "1" || ctx["timeZone"] != "Asia/Shanghai" || ctx["evaluatedAt"] != nil && ctx["evaluatedAt"] != "" {
		t.Fatal("预览未固定账套、动作与版本")
	}
	if sizeOf(r["beforeRows"]) != 0 || sizeOf(r["afterRows"]) != 1 || r["afterRows"].([]any)[0].(object)["objectId"] != store {
		t.Fatal("新身份继承旧选择")
	}
}

// checkLegacyImpact 原独立成员预览仍只提供原影响和票据。
func checkLegacyImpact(t *testing.T, f *fixture, rid, uid uint32) {
	c := allocationCase{fixture: f, roleID: rid}
	in := c.input(t, uid)
	p := f.call(t, allocationPreview, in, 200)
	if p["review"] != nil || sizeOf(p["before"]) != 1 || p["ticket"] == nil || p["ticket"] == "" {
		t.Fatal("原单笔预览变化")
	}
	old := object{"action": "LIMIT", "roleId": rid, "requestKey": "old-limit"}
	f.call(t, allocationPreview, old, 410)
	f.call(t, allocationChange, old, 410)
}
