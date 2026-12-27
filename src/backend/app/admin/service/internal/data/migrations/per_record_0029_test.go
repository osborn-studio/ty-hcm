// 合拆的整卡引用保护只允许从上一版多原单保护或已登记的前版升级。
package migrations

import "testing"

// TestPER0029CardGuardInstall 从空库和多原单版本各自安装，再重复安装核对相同目录。
func TestPER0029CardGuardInstall(t *testing.T) {
	fresh := orgDB(t)
	checkOK(t, applyPERGuard(t.Context(), fresh))
	current := guardFingerprint9(t, fresh)
	if current != perCardOwnerFingerprint || current == perMultiOriginFingerprint {
		t.Fatal("仍是多原单保护，未安装合并整卡引用规则")
	}
	requireStoredBodies9(t, fresh, current)
	repeatGuard9(t, fresh)
	requireStoredBodies9(t, fresh, current)
	// 前一版按其原始安装顺序构建，不能在旧目录提前套用新函数。
	db := priorProtection(t)
	previous := incrementGuardDDL + "\n" + releaseGuardDDL + "\n" + relationGuardDDL + "\n" + monthGuardDDL + "\n" + recutGuardDDL + "\n" + seatReviewDDL
	mustExec(t, db, perInstallSQL(previous))
	requireStoredBodies9(t, db, perMultiOriginFingerprint)
	checkOK(t, applyPERGuard(t.Context(), db))
	requireStoredBodies9(t, db, current)
	repeatGuard9(t, db)
	requireStoredBodies9(t, db, current)
}
