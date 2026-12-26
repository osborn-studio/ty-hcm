// 已切换目录重启仍须拒绝被旧备份带回的原件。
package migrations

import (
	"os"
	"path/filepath"
	"testing"
)

// TestPER0009Restore 仅恢复合成旧件，数据库许可、账面和档案映射保持不变。
func TestPER0009Restore(t *testing.T) {
	db := batchDB(t)
	raw := []byte("archived-restart")
	p := fileRef8(t, db, raw)
	f := legacyFile8(t, db, p, raw)
	t.Setenv("PLAT_PER_MATERIAL_DIR", f.root)
	c, key := conversion8(t, db, p)
	checkOK(t, c.Transfer(t.Context(), db, signConversion8(t, c, key)))
	// 在库中保存真实迁出回执，先验证目标状态可以合法启动。
	checkOK(t, applyPERGuard(t.Context(), db))
	create := func() error { t.Fatal("重启调用旧建表入口"); return nil }
	checkOK(t, PreparePER(t.Context(), db, signGuard9(t, db), create))
	permit := signGuard9(t, db)
	checkOK(t, os.WriteFile(filepath.Join(f.root, f.key), raw, 0600))
	if PreparePER(t.Context(), db, permit, create) == nil {
		t.Fatal("已迁出的旧件复现后仍允许重启")
	}
}
