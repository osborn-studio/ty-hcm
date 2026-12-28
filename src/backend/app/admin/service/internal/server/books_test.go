// 在整合服务上按会话隔离企业账套，原版不开放新入口。
package server_test

import (
	"go-wind-admin/app/admin/service/internal/accounts"
	"go-wind-admin/app/admin/service/internal/adminchange"
	"go-wind-admin/app/admin/service/internal/allocation"
	"go-wind-admin/app/admin/service/internal/directory"
	"go-wind-admin/app/admin/service/internal/identity"
	"go-wind-admin/app/admin/service/internal/roles"
	"go-wind-admin/app/admin/service/internal/server"
	"go-wind-admin/app/admin/service/internal/service"
	"testing"
)

// bookFixture 仅对指定隔离数据库开启选账装配。
func bookFixture(t *testing.T) *fixture {
	t.Helper()
	return selectableBook(t, workspaceFixture(t))
}

// selectableBook 在原有管理授权基础上启用真实选账。
func selectableBook(t *testing.T, f *fixture) *fixture {
	t.Helper()
	db := f.db.Client
	auth := identity.New(db, f.key)
	rs := roles.New(db)
	m := service.Management{Directory: directory.NewWithMode(db, auth, directory.BooksMode), Allocations: allocation.New(db, rs), Authority: adminchange.New(rs)}
	svc := service.NewPlatform(auth, rs, accounts.New(rs, auth), m)
	f.views = &views0015{keys: keys0034(t, "NAME", "ID")}
	svc.ApprovalViews, svc.Database = f.views, db
	f.platform = svc
	f.auth = auth
	f.http = server.NewHTTP(svc)
	return f
}

// TestBookRoutes 验证登录前后、开账权限及候选外选择在真实服务端受限。
func TestBookRoutes(t *testing.T) {
	f := bookFixture(t)
	f.call(t, "books", nil, 401)
	f.token = f.call(t, "login", f.login, 200)["access_token"].(string)
	books := f.call(t, "books", nil, 200)
	items, ok := books["items"].([]any)
	if !ok || len(items) != 1 || books["selectedId"] != items[0].(map[string]any)["id"] {
		t.Fatal("首个核准账套未直达")
	}
	f.call(t, "books/select", object{"bookId": "999999"}, 403)
	f.call(t, "books", object{"approvalId": "arbitrary"}, 403)
	f.call(t, "me", nil, 200)
}
