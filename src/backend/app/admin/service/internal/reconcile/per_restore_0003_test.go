// 以既有恢复工具验证安装盘点来自真实恢复的副本。
package reconcile

import (
	"go-wind-admin/app/admin/service/internal/data/migrations"
	"testing"
)

// TestPER0003RestoredLedger 使用当前用例独占模式，恢复前后核验企业账面与结构。
func TestPER0003RestoredLedger(t *testing.T) {
	f := sample(t)
	before, err := f.db.PERInventory(f.ctx)
	check(t, err)
	if before.Stage != "0010" || len(before.Tenants) == 0 {
		t.Fatal("缺少待核企业或目录")
	}
	// 真实导出并在隔离模式中还原，随后重新巡检。
	b := f.backup(t)
	check(t, f.restore(t, b))
	after, err := f.db.PERInventory(f.ctx)
	check(t, err)
	if before.Fingerprint != after.Fingerprint || after.Stage != "0010" || len(migrations.PERDrift(before, after)) != 0 {
		t.Fatal("真实恢复后目录或企业账实不一致")
	}
}
