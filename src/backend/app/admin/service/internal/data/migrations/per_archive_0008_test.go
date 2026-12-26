// 原批签发事实不可改。迁出失败保持两端隔离，回到同一份凭据继续。
package migrations

import (
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"testing"
	"time"

	"go-wind-admin/app/admin/service/internal/per/envelope"
)

// archiveKeys8 仅在当前合成场景使用两把独立密钥。
func archiveKeys8(t *testing.T) *envelope.Envelope {
	t.Helper()
	k := envelope.EnvelopeKeys{Tenant: 1, Version: 1}
	rand.Read(k.SealKey[:])
	rand.Read(k.MatchKey[:])
	k.SealCheck, k.MatchCheck = k.Checks()
	env, err := envelope.NewEnvelope(k)
	checkOK(t, err)
	return env
}

// archivePiece8 将账套、归属和签发依据绑定到可回读的合成原件。
func archivePiece8(t *testing.T, db *sql.DB, data []byte) PERPiece {
	t.Helper()
	digest := sha256.Sum256(data)
	p := PERPiece{Tenant: 1, Book: 1, Person: 11, Subject: "P1", Company: "A", Kind: "ARTIFACT", Row: 81, Field: "RECORD",
		Edition: 1, Command: 1, File: 27, Version: "v1", Digest: hex.EncodeToString(digest[:]), Proof: "proof-81", Due: time.Now().UTC().Add(time.Hour).Truncate(time.Second)}
	const ins = `INSERT INTO hcm_per_artifact(id,tenant_id,book_id,batch_id,kind,file_id,file_version,digest,manifest,state,archive_ref)
 VALUES($1,$2,$3,72,'ROSTER',$4,$5,$6,'{"version":1,"count":1}','ISSUED','archive-1')`
	checkOK(t, execPER0004(t, db, ins, p.Row, p.Tenant, p.Book, p.File, p.Version, p.Digest))
	return p
}

// TestPER0008ArchiveRestart 首次入库密文回读成功，重启仍以相同凭据核验。
func TestPER0008ArchiveRestart(t *testing.T) {
	db := batchDB(t)
	data := []byte("isolated-legacy-object")
	piece := archivePiece8(t, db, data)
	vault := archiveKeys8(t)
	id, err := piece.stage(t.Context(), db, vault, data)
	checkOK(t, err)
	// 重启不再使用外部原文，只回读原件密封版本。
	again, err := piece.stage(t.Context(), db, vault, nil)
	checkOK(t, err)
	if id <= 0 || id != again {
		t.Fatal("重复归档或没有稳定映射")
	}
	assertArchive8(t, db, piece, data)
	rejectChanged8(t, db, vault, piece)
}

// assertArchive8 核实原摘要和企业范围、保留期限、密封状态与映射完整性。
func assertArchive8(t *testing.T, db *sql.DB, p PERPiece, data []byte) {
	t.Helper()
	const q = `SELECT count(*)=1 AND bool_and(a.original_digest=f.digest AND s.digest=f.digest
 AND s.cipher<>$1 AND s.erase_state='SEALED' AND a.state='ISOLATED' AND s.person_id=$2
 AND r.subject_key=$3 AND r.state='CLOSED' AND r.due_at=$4 AND a.proof_ref=$5)
 FROM hcm_per_archive_map a JOIN hcm_per_secret s ON (s.tenant_id,s.id)=(a.tenant_id,a.secret_id)
 JOIN hcm_per_artifact f ON (f.tenant_id,f.id)=(a.tenant_id,a.row_id)
 JOIN hcm_per_retention r ON (r.tenant_id,r.secret_id)=(a.tenant_id,a.secret_id)
 WHERE a.tenant_id=$6 AND f.state='ISSUED'`
	// 回读状态和用途，不允许在密封后提前开放。
	var ok bool
	checkOK(t, db.QueryRowContext(t.Context(), q, data, p.Person, p.Subject, p.Due, p.Proof, p.Tenant).Scan(&ok))
	if !ok {
		t.Fatal("旧件签发、保留依据或隔离映射不符")
	}
}

// rejectChanged8 换人、换密钥及改密文不能续接。
func rejectChanged8(t *testing.T, db *sql.DB, v *envelope.Envelope, p PERPiece) {
	t.Helper()
	other := p
	other.Person, other.Subject = 12, "P2"
	if _, err := other.stage(t.Context(), db, v, nil); err == nil {
		t.Fatal("错人续接")
	}
	if _, err := p.stage(t.Context(), db, archiveKeys8(t), nil); err == nil {
		t.Fatal("错钥续接")
	}
	// 模拟存储破损。不得重建覆盖现场。
	checkOK(t, execPER0004(t, db, `UPDATE hcm_per_secret SET cipher=$1 WHERE person_id=$2`, []byte{1}, p.Person))
	if _, err := p.stage(t.Context(), db, v, nil); err == nil {
		t.Fatal("损坏密文仍可迁出")
	}
}
