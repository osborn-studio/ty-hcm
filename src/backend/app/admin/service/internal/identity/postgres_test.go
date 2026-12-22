// 使用隔离 PostgreSQL 模式检查平台账号默认值和正式预设的联动。
package identity

import (
	"crypto/rand"
	"go-wind-admin/app/admin/service/internal/scopetest"
	"os"
	"testing"

	platformcrypto "github.com/tx7do/go-utils/crypto"
	"go-wind-admin/app/admin/service/internal/localdb"
	"go-wind-admin/app/admin/service/internal/roles"
	"go-wind-admin/pkg/entgo/viewer"
)

// TestLoginPostgres 真实预设绑定后识别管理员，撤销后旧窗口即时收权。
func TestLoginPostgres(t *testing.T) {
	raw := os.Getenv("PLAT_TEST_DSN")
	// 只使用显式配置的隔离库，不复用开发数据。
	if raw == "" {
		t.Skip("未提供隔离 PostgreSQL 库")
	}
	db, err := localdb.OpenTest(t.Context(), raw)
	// 不回显连接参数。
	if err != nil {
		t.Fatal("无法打开隔离 PostgreSQL 模式")
	}
	defer db.Close()
	expect(t, db.Prepare(t.Context()), nil)
	f := postgresAccount(t, db)
	tok := f.login(t)
	f.allowed(t, tok, true, "platform:admin")
	// 仅在本用例隔离模式内模拟外部已完成的撤权。
	f.db.MembershipRole.Update().SetStatus("DISABLED").SaveX(f.ctx)
	f.allowed(t, tok, false)
}

// postgresAccount 按正式初始化顺序准备测试身份。
func postgresAccount(t *testing.T, db *localdb.Database) fixture {
	t.Helper()
	key, err := platformcrypto.GenerateAESKey(32)
	expect(t, err, nil)
	f := fixture{ctx: viewer.NewSystemViewerContext(t.Context()), db: db.Client, key: string(key), name: rand.Text(), secret: rand.Text()}
	a, err := db.Account(f.ctx, f.name, f.secret)
	expect(t, err, nil)
	// 角色模板的创建本身不代表账号获权。
	expect(t, roles.New(db.Client).EnsurePresets(f.ctx, a.TenantID), nil)
	expect(t, db.BindAdmin(f.ctx, a), nil)
	scopetest.Grant(t, db.Client, scopetest.Principal{Tenant: a.TenantID, User: a.UserID, Member: a.MembershipID})
	f.manager = New(db.Client, f.key)
	return f
}
