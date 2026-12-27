// 上代 0011 的关系轴保护须能升级，不能只验证新装。
package migrations

import "testing"

// TestPER0038MonthUpgrade 从关系轴版的真实目录升级并重装，不接受未登记目录。
func TestPER0038MonthUpgrade(t *testing.T) {
	db := priorProtection(t)
	mustExec(t, db, perInstallSQL(incrementGuardDDL+"\n"+releaseGuardDDL+"\n"+relationGuardDDL))
	requireStoredBodies9(t, db, perRelationFingerprint)
	// 许可仍须匹配真实起点和本次唯一目标。
	p := PERPermit{Before: requirePER0003Inventory(t, db, "0011"), Created: perRelationFingerprint, Installed: PERGuardFingerprint()}
	if !p.guardTarget() {
		t.Fatal("旧版无法升至当前目录")
	}
	p.Installed = perRelationFingerprint
	if p.guardTarget() {
		t.Fatal("旧目录不能继续作为新签发目标")
	}
	checkOK(t, applyPERGuard(t.Context(), db))
	requireStoredBodies9(t, db, PERGuardFingerprint())
	checkOK(t, Apply(t.Context(), db))
	requireStoredBodies9(t, db, PERGuardFingerprint())
}
