// 受控隔离区用物理存在性与库内凭据共同核对清旧结果。
package migrations

import (
	"database/sql"
	"os"
	"path/filepath"
	"testing"
)

// TestPER0008RestoreGap 恢复带回原件后即使迁出回执完整也须先阻止切换。
func TestPER0008RestoreGap(t *testing.T) {
	db := batchDB(t)
	raw := []byte("synthetic-restore")
	p := fileRef8(t, db, raw)
	file := legacyFile8(t, db, p, raw)
	t.Setenv("PLAT_PER_MATERIAL_DIR", file.root)
	c, key := conversion8(t, db, p)
	approval := signConversion8(t, c, key)
	checkOK(t, c.Transfer(t.Context(), db, approval))
	requireMissing8(t, db, c.Fence)
	// 模拟来源目录被旧备份恢复，试算只核存在性，不读旧字节。
	checkOK(t, os.WriteFile(filepath.Join(file.root, file.key), raw, 0600))
	trial, err := ReconcilePER(t.Context(), db, 1, c.Fence)
	checkOK(t, err)
	if trial.Gaps["RESTORE"] != 1 {
		t.Fatal("恢复旧件漏报")
	}
}

// requireMissing8 只有旧件确已清理才消除挂起项。
func requireMissing8(t *testing.T, db *sql.DB, f PERFence) {
	t.Helper()
	trial, err := ReconcilePER(t.Context(), db, 1, f)
	checkOK(t, err)
	if trial.Gaps["RESTORE"] != 0 || trial.Gaps["FILE"] != 0 {
		t.Fatal("已核迁出仍然挂起")
	}
}
