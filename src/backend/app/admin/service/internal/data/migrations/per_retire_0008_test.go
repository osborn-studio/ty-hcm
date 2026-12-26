// 清除失败不开放资料，恢复后重用已核实密文，旧快照仍留原摘要。
package migrations

import (
	"context"
	"crypto/rand"
	"database/sql"
	"os"
	"path/filepath"
	"testing"
)

// heldObject8 在真实隔离目录模拟清除失败，其余行为仍用受控文件实现。
type heldObject8 struct {
	archiveFile8 // 当前受控对象
}

// retire 拒绝清除，不能误记原件已经封闭。
func (h heldObject8) retire(_ context.Context) error { return errPERGate }

// TestPER0008ArchiveRetire 原文只在密文提交且重新验读后清除。
func TestPER0008ArchiveRetire(t *testing.T) {
	db := batchDB(t)
	raw := []byte("synthetic-private-source")
	p := archivePiece8(t, db, raw)
	v := archiveKeys8(t)
	file := legacyFile8(t, db, p, raw)
	if err := p.move(t.Context(), db, v, heldObject8{file}); err == nil {
		t.Fatal("清除失败却放开切换")
	}
	// 先对照封闭状态，再检查旧件仍可恢复。
	assertArchive8(t, db, p, raw)
	rejectRetire8(t, db, p, file)
	checkOK(t, p.move(t.Context(), db, v, file))
	checkOK(t, p.move(t.Context(), db, v, file))
	requireMoved8(t, db, p, file)
}

// rejectRetire8 错误密钥不能删旧，正确密钥可在原记录继续完成。
func rejectRetire8(t *testing.T, db *sql.DB, p PERPiece, file archiveFile8) {
	t.Helper()
	if err := p.move(t.Context(), db, archiveKeys8(t), file); err == nil {
		t.Fatal("换钥误删")
	}
	if _, err := os.Stat(filepath.Join(file.root, file.key)); err != nil {
		t.Fatal("原文过早消失")
	}
}

// legacyFile8 以人工专库和私有临时根模拟旧文件登记，不借用线上配置。
func legacyFile8(t *testing.T, db *sql.DB, p PERPiece, raw []byte) archiveFile8 {
	t.Helper()
	f := archiveFile8{root: t.TempDir(), key: rand.Text()}
	checkOK(t, os.WriteFile(filepath.Join(f.root, f.key), raw, 0600))
	const q = `INSERT INTO files(id,tenant_id,provider,file_guid,content_hash,size) VALUES($1,$2,'LOCAL',$3,$4,$5)`
	checkOK(t, execPER0004(t, db, q, p.File, p.Tenant, f.key, p.Digest, len(raw)))
	return f
}

// requireMoved8 回读状态与原签发摘要，确保两次重启仍只有一份密文。
func requireMoved8(t *testing.T, db *sql.DB, p PERPiece, f archiveFile8) {
	t.Helper()
	if _, err := os.Stat(filepath.Join(f.root, f.key)); !os.IsNotExist(err) {
		t.Fatal("旧引用仍可读")
	}
	const q = `SELECT count(*)=1 AND bool_and(a.state='MOVED' AND a.original_digest=$1
 AND s.erase_state='SEALED' AND s.digest=$1 AND s.cipher IS NOT NULL)
 FROM hcm_per_archive_map a JOIN hcm_per_secret s ON s.id=a.secret_id AND s.tenant_id=a.tenant_id
 WHERE a.tenant_id=$2 AND a.row_id=$3`
	// 同一次回读检查状态和原件摘要。
	var ok bool
	checkOK(t, db.QueryRowContext(t.Context(), q, p.Digest, p.Tenant, p.Row).Scan(&ok))
	if !ok {
		t.Fatal("重入重复迁出或错误开放")
	}
}
