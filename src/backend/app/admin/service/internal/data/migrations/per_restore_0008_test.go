// 恢复的旧原件已到期时只能复清，不能使密文或原入口复活。
package migrations

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

// TestPER0008RestorePurge 按原回执复清到期旧件，永不新建归档。
func TestPER0008RestorePurge(t *testing.T) {
	db := batchDB(t)
	raw := []byte("synthetic-restored-source")
	p := archivePiece8(t, db, raw)
	v := archiveKeys8(t)
	f := legacyFile8(t, db, p, raw)
	checkOK(t, p.move(t.Context(), db, v, f))
	// 模拟恢复了已经过期的旧备份，保留原有已迁出凭据。
	p.Due = time.Now().UTC().Add(-time.Hour).Truncate(time.Second)
	checkOK(t, execPER0004(t, db, `UPDATE hcm_per_retention SET due_at=$1 WHERE tenant_id=$2`, p.Due, p.Tenant))
	checkOK(t, os.WriteFile(filepath.Join(f.root, f.key), raw, 0600))
	checkOK(t, p.move(t.Context(), db, v, f))
	requireMoved8(t, db, p, f)
}
