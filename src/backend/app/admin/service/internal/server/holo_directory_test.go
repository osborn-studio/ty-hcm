// 独立目录实例的真实 Kratos 路由、审计与存储回读。
package server_test

import (
	"crypto/rand"
	"go-wind-admin/app/admin/service/internal/directory"
	"go-wind-admin/app/admin/service/internal/identity"
	"go-wind-admin/app/admin/service/internal/server"
	"go-wind-admin/app/admin/service/internal/service"
	"go-wind-admin/pkg/entgo/viewer"
	"testing"
)

// directoryFixture 每次创建一个全新的 PostgreSQL 模式，复用平台首管的核准记录。
func directoryFixture(t *testing.T) *fixture {
	f := start(t)
	db := f.db.Client
	ensure(t, directory.SeedPermissions(viewer.NewSystemViewerContext(t.Context()), db))
	auth := identity.New(db, f.key)
	deps := service.Management{Directory: directory.New(db, auth, true)}
	svc := service.NewPlatform(auth, nil, nil, deps)
	f.http = server.NewHTTP(svc)
	return f
}

// TestDirectoryHTTP 验证隔离模式仅保留基础认证及通用管理。
func TestDirectoryHTTP(t *testing.T) {
	f := directoryFixture(t)
	f.call(t, "org-units", nil, 401)
	f.token = f.call(t, "login", f.login, 200)["access_token"].(string)
	f.call(t, "hcm/roles", nil, 404)
	if f.call(t, "me", nil, 200)["homePath"] != "/app/opm/org_unit" {
		t.Fatal("隔离入口错误")
	}
	// 重放只保留第一次结果。
	data := object{"code": "A", "name": "一号店", "type": "COMPANY", "status": "ON"}
	change := object{"requestKey": rand.Text(), "data": data}
	created := f.call(t, "org-units", change, 200)
	if f.call(t, "org-units", change, 200)["id"] != created["id"] {
		t.Fatal("重复创建")
	}
	data["name"] = "不同内容"
	f.call(t, "org-units", change, 409)
	assertDirectoryReceipt(t, f, created)
}

// assertDirectoryReceipt 数据必须来自实际回读，涉密字段不能作为响应。
func assertDirectoryReceipt(t *testing.T, f *fixture, created object) {
	t.Helper()
	rows := f.call(t, "org-units?all=true", nil, 200)
	if rows["total"] != "1" || rows["rootCount"] != "1" {
		t.Fatalf("目录计数 %v", rows)
	}
	row := rows["items"].([]any)[0].(object)
	if row["version"] != created["version"] || row["name"] != "一号店" {
		t.Fatal("版本或数据未持久化")
	}
	ctx := viewer.NewSystemViewerContext(t.Context())
	if f.db.Client.DirectoryChange.Query().CountX(ctx) != 1 {
		t.Fatal("审计数量错误")
	}
}
