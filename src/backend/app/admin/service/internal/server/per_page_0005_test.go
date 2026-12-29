// 入职页面在真实授权和隔离合成库中核对返回。
package server_test

import (
	"github.com/stretchr/testify/require"
	org "go-wind-admin/app/admin/service/internal/data/ent/hcmorgversion"
	"testing"
)

// TestPERPage0005Scopes 只列实际获权的公司门店组合。
func TestPERPage0005Scopes(t *testing.T) {
	x := startFormal0037(t)
	x.manager0037(t)
	db, ctx := x.db.Client, x.ctx
	// 合成雇主与门店使用同一个核准目录。
	store := db.HcmOrgVersion.Query().Where(org.OrgID(4001)).OnlyX(ctx)
	db.HcmOrgVersion.Update().Where(org.OrgID(*store.ParentID)).SetCode("co1").SetName("合成公司").ExecX(ctx)
	out := x.reader.call(t, "enterprise-personnel/drafts/posts", object{"scopesOnly": true, "day": x.day}, 200)
	require.Equal(t, []any{object{"company": "co1", "companyName": "合成公司", "store": "4001", "storeName": "一店", "editable": []any{"amount", "company", "employment", "exemptReason", "login", "mode", "name", "noProbation", "payGroup", "position", "probationEnd", "proxyDetail", "proxyKind", "seat", "start", "store", "supervisor"}}}, out["scopes"])
	require.Empty(t, out["items"])
}

// TestPERPage0005PostNames 姓名和岗位来自当日任职，不能混入别店。
func TestPERPage0005PostNames(t *testing.T) {
	x := startFormal0037(t)
	x.manager0037(t)
	db, ctx := x.db.Client, x.ctx
	db.HcmPerPerson.Update().SetDisplayName("合成上级").ExecX(ctx)
	db.HcmPerPostVersion.Update().SetReportsTo("post1").ExecX(ctx)
	q := object{"store": "4001", "company": "co1", "day": x.day}
	out := x.reader.call(t, "enterprise-personnel/drafts/posts", q, 200)
	row := out["items"].([]any)[0].(object)
	require.Contains(t, row["organizationPath"], "一店")
	require.Equal(t, "一店", row["departmentName"])
	require.Equal(t, []any{object{"key": x.supervisor, "name": "合成上级", "position": "post1", "positionName": "合成店员"}}, row["managers"])
	q["store"] = "4999"
	require.NotContains(t, x.reader.call(t, "enterprise-personnel/drafts/posts", q, 403), "items")
}

// TestPERPage0005Job 允许修改时应能回读整份安排，其他人不能取得金额。
func TestPERPage0005Job(t *testing.T) {
	x := startFormal0037(t)
	row := x.register0037(t)
	item := x.reader.call(t, pageEntries1, object{}, 200)["items"].([]any)[0].(object)
	require.Contains(t, item["actions"], "EDIT_JOB")
	require.Contains(t, item["situation"], "手机号")
	q := object{"caseId": item["caseId"], "purpose": "EDIT_JOB"}
	page := x.reader.call(t, verifyPath+"read", q, 200)
	a := page["arrangement"].(object)
	require.Equal(t, "6300.00", a["salary"])
	require.Equal(t, "pay2", a["payGroup"])
	require.Equal(t, "COUNT", a["seat"])
	require.Equal(t, x.supervisor, a["supervisor"])
	require.NotContains(t, x.checker.call(t, verifyPath+"read", q, 403), "arrangement")
	// 已取消的原单只能重开。
	x.cancelDraft43(t, row)
	item = x.reader.call(t, pageEntries1, object{}, 200)["items"].([]any)[0].(object)
	require.Contains(t, item["actions"], "REFILL")
	require.NotContains(t, item["actions"], "EDIT_JOB")
}

// TestPERPage0005Returned 列表仅展示本单有权的补交原因。
func TestPERPage0005Returned(t *testing.T) {
	e := startE2EFormal(t, e2eMode{mode: "SELF"})
	f := e.prepareSelf(t)
	e.declareSelf(t, f)
	view := e.verification(t, "PENDING")
	item := readingItem36(t, view, "phone")
	req := itemRequest36(view["target"].(object), "phone", int32(item["generation"].(float64)))
	delete(req, "pass")
	delete(req, "verified")
	req["explanation"] = "请重新核对本机号码"
	e.x.reader.call(t, verifyPath+"item/verify", req, 200)
	// 另一位处理人没有本店列表资格。
	out := e.x.reader.call(t, pageEntries1, object{}, 200)
	require.Contains(t, out["items"].([]any)[0].(object)["situation"], "请重新核对本机号码")
	require.Empty(t, e.x.checker.call(t, pageEntries1, object{}, 200)["items"])
}
