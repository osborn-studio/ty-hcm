// 实际登录、选账与服务端动态路由成对校验。
package server_test

import (
	"reflect"
	"testing"
)

// entryRoot 原有工作台根节点必须保留。
func entryRoot(t *testing.T, f *fixture, versions ...string) object {
	t.Helper()
	out, code := entryGet(t, f, "routes", versions...)
	if code != 200 || sizeOf(out["items"]) != 1 {
		t.Fatalf("导航响应异常 %d", code)
	}
	return out["items"].([]any)[0].(object)
}

// TestPEREntryRoutesPair 受限和整店授权都应有菜单，详情只允许隐藏匹配。
func TestPEREntryRoutesPair(t *testing.T) {
	for _, restricted := range []bool{true, false} {
		var items func([]object) []object
		if restricted {
			items = entryGroup
		}
		f := entryUser(t, personnelFixture(t, items))
		old := entryRoot(t, f)
		root := entryRoot(t, f, "1")
		// 只追加一对路由，原首页不变。
		if root["redirect"] != old["redirect"] || sizeOf(root["children"]) != sizeOf(old["children"])+2 {
			t.Error("入口对缺失或改变首页")
			continue
		}
		rows := root["children"].([]any)
		checkEntryPair(t, rows[len(rows)-2].(object), rows[len(rows)-1].(object))
	}
}

// checkEntryPair 只允许从列表选择进入详情。
func checkEntryPair(t *testing.T, list, detail object) {
	t.Helper()
	if list["path"] != "/app/personnel" || list["component"] != "/app/personnel/index" || list["meta"].(object)["hideInMenu"] == true {
		t.Fatal("列表不可用")
	}
	if detail["path"] != "/app/personnel/detail/:ref" || detail["component"] != "/app/personnel/detail/index" || detail["meta"].(object)["hideInMenu"] != true {
		t.Fatal("详情未隐藏或路径错误")
	}
	if detail["redirect"] != "" {
		t.Fatal("详情不允许跳转")
	}
}

// TestPEREntryRoutesNoAccess 其他动作及管理员身份不能推导名册菜单。
func TestPEREntryRoutesNoAccess(t *testing.T) {
	f := perFixture(t)
	id, login := bindEditor(t, f)
	directCommit(t, f, directRequest(t, f, id, "GRANT"))
	perDirect(t, f, id, "match")
	staff := perLoginHTTP(t, f, login)
	// 工作台和既有菜单保持原顺序和内容。
	for _, who := range []*fixture{f, staff} {
		if !reflect.DeepEqual(entryRoot(t, who), entryRoot(t, who, "1")) {
			t.Fatal("无权时导航改变")
		}
	}
	out, code := entryGet(t, staff, perCapabilitiesPath, "1")
	if code != 200 || sizeOf(out["rosterEntries"]) != 0 {
		t.Fatal("其他权限越权或丢失")
	}
	checkPERProjection(t, out, "match")
}

// TestPEREntryRoutesBook 多账登录未选时仅保留选账，切换后原凭据失效。
func TestPEREntryRoutesBook(t *testing.T) {
	f := bookFixture(t)
	rows := approvedOpening(t, f)
	f.token = f.call(t, "login", f.login, 200)["access_token"].(string)
	book := f.call(t, "books", bookPayload(rows[0], "A"), 200)
	first := perLoginHTTP(t, f, f.login)
	root := entryRoot(t, first, "1")
	// 工作台不能遮住选账。
	if root["redirect"] != "/app/books" || sizeOf(root["children"]) != 1 || root["children"].([]any)[0].(object)["path"] != "/app/books" {
		t.Fatal("未选账已展示其他入口")
	}
	first.call(t, "books/select", object{"bookId": book["id"]}, 200)
	if _, code := entryGet(t, first, "routes", "1"); code != 401 {
		t.Fatalf("旧会话状态 %d", code)
	}
}

// TestPEREntryRoutesLegacy 新旧客户端并行，撤权发生在导航和能力请求之间。
func TestPEREntryRoutesLegacy(t *testing.T) {
	f := personnelFixture(t, entryGroup)
	id, login := bindEditor(t, f)
	directCommit(t, f, directRequest(t, f, id, "GRANT"))
	receipt := perDirect(t, f, id, "roster")
	staff := perLoginHTTP(t, f, login)
	old := entryRoot(t, staff)
	// 不支持的版本和未声明版本不能多出路由。
	if !reflect.DeepEqual(old, entryRoot(t, staff, "2")) || sizeOf(entryRoot(t, staff, "1")["children"]) != sizeOf(old["children"])+2 {
		t.Fatal("版本协商错误")
	}
	revokeEntry(t, f, id, receipt)
	if _, code := entryGet(t, staff, perCapabilitiesPath, "1"); code != 403 {
		t.Fatal("沿用了撤权前的能力")
	}
	if !reflect.DeepEqual(old, entryRoot(t, staff, "1")) {
		t.Fatal("撤权后仍可进入")
	}
}

// revokeEntry 使用原审批回执走完整预览与确认。
func revokeEntry(t *testing.T, f *fixture, id any, receipt object) {
	t.Helper()
	q := directRequest(t, f, id, "REVOKE")
	q["recordId"], q["recordVersion"] = receipt["id"], receipt["version"]
	directCommit(t, f, q)
}
