// 已有 0010 的安装必须核验同版账实、时限及作用域。
package localdb

import (
	"testing"
	"time"

	"go-wind-admin/app/admin/service/internal/data/migrations"
)

// TestPER0003Restart 现有 0010 仅允许账实和核验范围均匹配的重复安装。
func TestPER0003Restart(t *testing.T) {
	d := perInstallFixture(t)
	p := rehearsePER(t, d)
	signPERPermit(t, p)
	if err := d.Prepare(t.Context()); err != nil {
		t.Fatal("首次安装失败")
	}
	// 重启时以已安装目录作为前置条件。
	p.Before = perRead(t, d)
	p.Restored = p.Before
	p.Created = p.Installed
	checkPERDenials(t, d, p)
	signPERPermit(t, p)
	if err := d.Prepare(t.Context()); err != nil {
		t.Fatal("同版复验重启失败", err)
	}
}

// checkPERDenials 拒绝过期、异库、错模式、未冻结和复用凭据。
func checkPERDenials(t *testing.T, d *Database, p migrations.PERPermit) {
	t.Helper()
	for name, change := range map[string]func(*migrations.PERPermit){
		"过期":    func(v *migrations.PERPermit) { v.Expires = time.Now().Add(-time.Hour).Unix() },
		"异库":    func(v *migrations.PERPermit) { v.Database += "x" },
		"异模式":   func(v *migrations.PERPermit) { v.Schema += "x" },
		"旧程序":   func(v *migrations.PERPermit) { v.Fence.Frozen = false },
		"租约":    func(v *migrations.PERPermit) { v.Fence.InFlight = 1 },
		"恢复账实差": func(v *migrations.PERPermit) { v.Restored.Tenants = []migrations.PERTenantInventory{{Tenant: 3}} },
	} {
		// 每次只改变一个条件并重新签发。
		q := p
		change(&q)
		signPERPermit(t, q)
		if d.Prepare(t.Context()) == nil {
			t.Fatal("未阻断", name)
		}
	}
}
