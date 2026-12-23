//go:build perlive && linux

// 本文件通过本轮真实 Linux 服务验证独立登录、选账和重启会话。
package server_test

import (
	"crypto/rand"
	"encoding/base64"
	"fmt"
	// 测试入口只组织真实HTTP验收，不替换业务响应。
	"strings"
	"testing"

	"github.com/tx7do/go-utils/crypto"
	"go-wind-admin/app/admin/service/internal/directory"
	"go-wind-admin/app/admin/service/internal/roles"
	"go-wind-admin/app/admin/service/internal/scopetest"
	"go-wind-admin/pkg/entgo/viewer"
)

// TestPERAcceptanceLiveSession 核对真实登录、选账及独立进程重启后的会话失效。
func TestPERAcceptanceLiveSession(t *testing.T) {
	f := perLabSessionFixture(t)
	f.token = perLoginHTTP(t, f, f.login).token
	selected := perLabCheckSession(t, f)
	// 选账返回的新会话替代登录会话，并保留原账套上下文。
	f.token = f.call(t, "books/select", object{"bookId": selected}, 200)["access_token"].(string)
	old := f.token
	perLabRestart(t, f)
	fresh := f.token
	f.token = old
	// 进程重启后，旧选账令牌在两个真实入口均须失效。
	f.call(t, "me", nil, 401)
	f.call(t, "books", nil, 401)
	f.token = fresh
	if got := perLabCheckSession(t, f); got != selected {
		t.Fatal("重启后的新会话未保留原选账")
	}
}

// perLabSessionFixture 按正式合成管理员流程准备身份、权限和登录材料。
func perLabSessionFixture(t *testing.T) *fixture {
	t.Helper()
	db := perLabDB(t)
	key, secret := rand.Text()[:16], rand.Text()
	a, err := db.Account(t.Context(), "operator", secret)
	ensure(t, err)
	// 预设角色、管理员绑定和范围授权均沿用平台正式初始化操作。
	ensure(t, roles.New(db.Client).EnsurePresets(t.Context(), a.TenantID))
	ensure(t, db.BindAdmin(t.Context(), a))
	scopetest.Grant(t, db.Client, scopetest.Principal{Tenant: a.TenantID, User: a.UserID, Member: a.MembershipID})
	ensure(t, directory.SeedPermissions(viewer.NewSystemViewerContext(t.Context()), db.Client))
	data, err := crypto.AesEncrypt([]byte(secret), []byte(key), []byte(key))
	ensure(t, err)
	// 登录材料只交给真实登录接口，不直接构造或复制会话。
	login := object{"username": "operator", "password": base64.StdEncoding.EncodeToString(data), "grant_type": "password"}
	f := &fixture{db: db, login: login, key: key}
	perLabWire(t, f)
	return f
}

// perLabCheckSession 通过真实 HTTP 核对唯一账套、已选账套和管理首页。
func perLabCheckSession(t *testing.T, f *fixture) any {
	t.Helper()
	books := f.call(t, "books", nil, 200)
	items, ok := books["items"].([]any)
	if !ok || len(items) != 1 {
		t.Fatal("真实账套响应必须恰好包含一个候选")
	}
	item, ok := items[0].(map[string]any)
	selected := books["selectedId"]
	// 首个核准账套应自动选中，me 应呈现整合管理首页。
	if !ok || selected == nil || selected != item["id"] {
		t.Fatal("真实账套响应的候选项与选中项不一致")
	}
	me := f.call(t, "me", nil, 200)
	routes := f.call(t, "routes", nil, 200)
	perLabCheckHome(t, me, routes)
	return selected
}

// perLabCheckHome 核对本人身份及首个根路由的真实首页。
func perLabCheckHome(t *testing.T, me, routes object) {
	t.Helper()
	items, ok := routes["items"].([]any)
	// 登录身份必须固定为本用例创建的 operator。
	if me["username"] != "operator" || !ok || len(items) == 0 {
		t.Fatal("真实身份或导航响应缺失")
	}
	root, ok := items[0].(object)
	// 首个根节点必须保留完整路由对象。
	if !ok {
		t.Fatal("首个导航根节点格式错误")
	}
	home := perLabHomePath(t, me, root)
	perLabCheckHomeRoute(t, routes, root, home)
}

// perLabHomePath 要求首页与同一身份的首个根 redirect 完全一致。
func perLabHomePath(t *testing.T, me, root object) string {
	t.Helper()
	home, homeOK := me["homePath"].(string)
	redirect, redirectOK := root["redirect"].(string)
	// 两个字段必须同时有效且指向同一页面。
	if !homeOK || !redirectOK || home != redirect {
		t.Fatal("首页与真实导航重定向不一致")
	}
	return home
}

// perLabCheckHomeRoute 核对有效子路由并排除所有旧 HCM 入口。
func perLabCheckHomeRoute(t *testing.T, routes, root object, home string) {
	t.Helper()
	children, ok := root["children"].([]any)
	// 首页必须来自首个根节点实际发布的子路由。
	if !ok || !perLabRouteChild(children, home) {
		t.Fatal("首页不属于真实导航的有效子路由")
	}
	// 新首页限制在整合应用内，导航不得残留旧入口。
	if !strings.HasPrefix(home, "/app/") || strings.Contains(fmt.Sprint(routes), "/hcm/") {
		t.Fatal("真实导航包含无效首页或旧 HCM 入口")
	}
}

// perLabRouteChild 判断首页是否精确匹配一个已发布子路由。
func perLabRouteChild(children []any, home string) bool {
	// 只在内存中核对当前响应的子路由。
	for _, item := range children {
		child, ok := item.(object)
		// 路由路径须为字符串并与首页精确相等。
		if ok && child["path"] == home {
			return true
		}
	}
	return false
}
