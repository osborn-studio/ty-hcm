// 从核准来源建立独立测试账号，验证原单、审批与预占同事务。
package server_test

import (
	"crypto/rand"
	"fmt"
	"go-wind-admin/pkg/entgo/viewer"
	"testing"
	"time"
)

// approvalEnv 经办人和独立审批人分别登录。
type approvalEnv struct {
	*matchEnv          // 经办人和配置人员
	checker   *fixture // 独立审批人
	account   any      // 供撤权使用的账号
	grant     object   // 审批资格回执
}

// approvalItems 审批只允许回读明确授权的表单字段。
func approvalItems(items []object) []object {
	items = draftItems(items, false)
	stores := items[len(items)-1]["objects"]
	fields := object{"staffNo": []string{"read"}, "arrivalDate": []string{"read"}}
	for _, key := range []string{"approve", "return", "withdraw", "recover", "exception_return"} {
		profile := approvalProfile(key, fields)
		items = append(items, object{"id": "per." + key, "resource": "personnel", "action": key, "name": "人事" + key, "objects": stores, "profile": profile})
	}
	return items
}

// approvalSetup 复用完整合成目录、身份和企业核准原件。
func approvalSetup(t *testing.T) *approvalEnv {
	t.Helper()
	return approvalWith(t, approvalItems)
}

// approvalWith 只有明确指定的合成目录才允许执行和终止。
func approvalWith(t *testing.T, items func([]object) []object) *approvalEnv {
	t.Helper()
	return approvalAt(t, items, "S1")
}

// approvalAt 让目录和核准来源使用相同门店号。
func approvalAt(t *testing.T, items func([]object) []object, store string) *approvalEnv {
	t.Helper()
	t.Setenv("PLAT_PER_MATERIAL_DIR", t.TempDir())
	f := personnelFixture(t, items)
	return approvalChecker(t, entryAt(t, f, store, "upload", "withdraw"))
}

// approvalChecker 使用独立账号，复用入职和历史采用的双人验证。
func approvalChecker(t *testing.T, m *matchEnv) *approvalEnv {
	t.Helper()
	f := m.fixture
	in := editorInput(t, f)
	data := in["directory"].(object)["data"].(object)
	data["username"], in["personKey"] = "independent_checker", "m2"
	f.call(t, editorPath+"/preview", in, 200)
	id := f.call(t, editorPath+"/apply", in, 200)["id"]
	// 独立审批人没有上传或入职经办权限。
	grant := perDirect(t, f, id, "approve")
	perDirect(t, f, id, "return")
	login := object{"username": data["username"], "password": data["password"], "grant_type": "password"}
	return &approvalEnv{m, perLoginHTTP(t, f, login), id, grant}
}

// completeEntry 填齐资料并附加真实原件，核准单位绑定当前预留段号。
func (a *approvalEnv) completeEntry(t *testing.T, reserve bool) object {
	t.Helper()
	return a.completeEntryOn(t, reserve, time.Now().UTC().Format(time.DateOnly))
}

// completeEntryOn 允许单独核对未来业务日和到岗证明。
func (a *approvalEnv) completeEntryOn(t *testing.T, reserve bool, day string) object {
	t.Helper()
	return a.fillEntry(t, reserve, day, nil)
}

// fillEntry 既有导入草稿只能原单补齐，人工新增走创建入口。
func (a *approvalEnv) fillEntry(t *testing.T, reserve bool, day string, existing object) object {
	t.Helper()
	q, action := draftCreate(), "create"
	if existing != nil {
		q, action = draftTarget(existing), "save"
		q["requestId"] = rand.Text()
	}
	q["updateMask"] = "staffNo,arrivalDate,employerKey,relation,worksiteKey,positionKey,payGroup,quotaKey,occupancyKey"
	q["data"] = object{"staffNo": "0007", "arrivalDate": day, "employerKey": "co1", "relation": "full", "worksiteKey": "S1", "positionKey": "post1", "payGroup": "pay1", "quotaKey": "quota1", "occupancyKey": "occ1"}
	saved := a.reader.call(t, draftPath+action, q, 200)
	// 预占政策和单位只从受控批准记录读取。
	a.policy(t, "APPROVAL", "occ1", object{"bookId": fmt.Sprint(a.book.ID), "company": "co1", "store": a.store, "sourceKey": "row-a", "sourceVersion": "1",
		"segmentNo": saved["segmentNo"], "arrivalDate": day, "quota": "quota1", "unit": "unit1", "share": "share1", "amount": "1", "reserve": reserve})
	return a.reader.call(t, draftPath+"upload", draftFile(saved, draftImage(t)), 200)
}

// approvalAction 只携带当前原单、修订号和页面读取的旧版。
func approvalAction(v object, action string) object {
	q := object{"action": action, "caseId": v["caseId"], "revisionNo": v["revisionNo"], "expectedVersion": v["version"]}
	if n, ok := v["generation"].(float64); ok && n > 0 {
		q["generation"] = n
	}
	return q
}

// approvalConfirm 在预览后再发真实写入。
func approvalConfirm(t *testing.T, f *fixture, q object) object {
	t.Helper()
	preview := f.call(t, approvalPath+"preview", q, 200)
	q["proof"], q["requestId"] = preview["proof"], rand.Text()
	return f.call(t, approvalPath+"change", q, 200)
}

// TestPERApprovalSubmit 合法单据只能提交一次，并生成独立待办和预占。
func TestPERApprovalSubmit(t *testing.T) {
	a := approvalSetup(t)
	saved := a.completeEntry(t, true)
	q := approvalAction(saved, "SUBMIT")
	a.reader.call(t, approvalPath+"preview", q, 409)
	a.call(t, approvalPath+"publish", approvalRule(t, a.matchEnv, object{"mode": "PERSON", "personKey": "m2"}), 200)
	out := approvalConfirm(t, a.reader, q)
	if out["state"] != "PENDING" || out["acceptNo"] == nil || out["generation"] != float64(1) {
		t.Fatal("未生成有效独立待办")
	}
	// 原请求重试与数据库回查。
	if a.reader.call(t, approvalPath+"change", q, 200)["acceptNo"] != out["acceptNo"] {
		t.Fatal("送审重试重复受理")
	}
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	if db.HcmTask.Query().OnlyX(ctx).State != "OPEN" || db.HcmPerSeat.Query().OnlyX(ctx).State != "HELD" || db.HcmExecution.Query().CountX(ctx) != 0 {
		t.Fatal("预占或待办数量不正确")
	}
}

// TestPERApprovalApprove 批准只登记一条执行指令，不能在审批时生效。
func TestPERApprovalApprove(t *testing.T) {
	a := approvalSetup(t)
	saved := a.completeEntry(t, false)
	a.call(t, approvalPath+"publish", approvalRule(t, a.matchEnv, object{"mode": "PERSON", "personKey": "m2"}), 200)
	out := approvalConfirm(t, a.reader, approvalAction(saved, "SUBMIT"))
	q := approvalAction(out, "APPROVE")
	a.reader.call(t, approvalPath+"preview", q, 403)
	got := approvalConfirm(t, a.checker, q)
	if got["state"] != "APPROVED" || got["execution"] != "READY" {
		t.Fatal("未生成待执行指令")
	}
	// 不预占政策下必须保留零实占和零预占。
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	if db.HcmExecution.Query().OnlyX(ctx).State != "READY" || db.HcmPerSeat.Query().CountX(ctx) != 0 || db.HcmPerPerson.Query().CountX(ctx) != 0 {
		t.Fatal("提前生效或伪造预占")
	}
}

// approvalProfile 为每个独立动作明确合法的原状态。
func approvalProfile(key string, fields object) object {
	state, node, action := "PENDING", "approve", key
	switch key {
	case "recover":
		action = "confirm"
	case "exception_return":
		state, action = "BLOCKED", "confirm"
	}
	// 恢复动作同一授权须能识别受阻状态。
	states := []string{state}
	if key == "recover" || key == "withdraw" {
		states = append(states, "BLOCKED")
	}
	return object{"fields": fields, "states": states, "flow": action, "node": node}
}
