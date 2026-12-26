// 迁出授权限定到已停写的库、模式、企业和单份资料，旧入口不暴露授权签名。
package migrations

import (
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"go-wind-admin/app/admin/service/internal/per/envelope"
	"testing"
	"time"
)

// conversion8 建立现场不可混用的签章与旧写者围栏。
func conversion8(t *testing.T, db *sql.DB, p PERPiece) (PERConversion, ed25519.PrivateKey) {
	t.Helper()
	lab := fenceLabDB(t)
	c := PERConversion{Piece: p, Expires: time.Now().Add(time.Minute).Unix()}
	c.Fence = lab.qualified(lab.noLoginRole(t))
	checkOK(t, db.QueryRowContext(t.Context(), `SELECT current_database(),current_schema(),session_user`).
		Scan(&c.Database, &c.Schema, &c.Fence.Installer))
	_, key, err := ed25519.GenerateKey(rand.Reader)
	checkOK(t, err)
	return c, key
}

// signConversion8 使用独立临时签发方签署原始清单。
func signConversion8(t *testing.T, c PERConversion, key ed25519.PrivateKey) PERApproval {
	t.Helper()
	raw, err := json.Marshal(c)
	checkOK(t, err)
	return PERApproval{Public: key.Public().(ed25519.PublicKey), Signature: ed25519.Sign(key, raw), Vault: archiveVault8(t, c.Piece)}
}

// archiveVault8 用不同于首版的密钥版本，证明迁移不写死版本号。
func archiveVault8(t *testing.T, p PERPiece) *envelope.Envelope {
	t.Helper()
	k := envelope.EnvelopeKeys{Tenant: p.Tenant, Version: 3}
	rand.Read(k.SealKey[:])
	rand.Read(k.MatchKey[:])
	k.SealCheck, k.MatchCheck = k.Checks()
	v, err := envelope.NewEnvelope(k)
	checkOK(t, err)
	return v
}

// TestPER0008ApprovedFile 受控旧附件必须先核准归属，清除时只读核实旧凭据。
func TestPER0008ApprovedFile(t *testing.T) {
	db := batchDB(t)
	raw := []byte("synthetic-proof-source")
	p := fileRef8(t, db, raw)
	file := legacyFile8(t, db, p, raw)
	t.Setenv("PLAT_PER_MATERIAL_DIR", file.root)
	c, key := conversion8(t, db, p)
	approval := signConversion8(t, c, key)
	// 先确认不合条件的路径没有任何数据库写入。
	rejectPermit8(t, db, c, approval)
	checkOK(t, c.Transfer(t.Context(), db, approval))
	checkOK(t, c.Transfer(t.Context(), db, approval))
	requireMoved8(t, db, p, file)
	verifyFile8(t, db, p)
}

// fileRef8 保留修订及原附件的版本与内容摘要。
func fileRef8(t *testing.T, db *sql.DB, data []byte) PERPiece {
	t.Helper()
	sum := sha256.Sum256(data)
	p := PERPiece{Tenant: 1, Book: 1, Person: 11, Subject: "P1", Company: "A", Kind: "FILE", Row: 84, Field: "ID",
		Edition: 1, Command: 1, File: 27, Version: "v1", Digest: hex.EncodeToString(sum[:]), Proof: "proof-84", Due: time.Now().UTC().Add(time.Hour).Truncate(time.Second)}
	const q = `INSERT INTO hcm_file_ref(id,tenant_id,book_id,revision_id,slot_key,file_id,file_version,content_digest,coverage)
 VALUES($1,$2,$3,1,'PER_png',$4,$5,$6,'{"version":1}')`
	checkOK(t, execPER0004(t, db, q, p.Row, p.Tenant, p.Book, p.File, p.Version, p.Digest))
	return p
}

// rejectPermit8 验签失败与有效签名但未冻结两条路径都须零写入。
func rejectPermit8(t *testing.T, db *sql.DB, c PERConversion, a PERApproval) {
	t.Helper()
	other := c
	other.Piece.Person, other.Piece.Subject = 12, "P2"
	if other.Transfer(t.Context(), db, a) == nil {
		t.Fatal("改人后许可仍可用")
	}
	c.Fence.Frozen = false
	_, key, err := ed25519.GenerateKey(rand.Reader)
	checkOK(t, err)
	if c.Transfer(t.Context(), db, signConversion8(t, c, key)) == nil {
		t.Fatal("未冻结仍可迁出")
	}
	// 先查拒绝时未落任何资料。
	var untouched bool
	checkOK(t, db.QueryRowContext(t.Context(), `SELECT NOT EXISTS(TABLE hcm_per_archive_map) AND NOT EXISTS(TABLE hcm_per_secret)`).Scan(&untouched))
	if !untouched {
		t.Fatal("拒绝前已写入")
	}
}

// verifyFile8 原修订引用不变，密钥版本跟随核准设施。
func verifyFile8(t *testing.T, db *sql.DB, p PERPiece) {
	t.Helper()
	const q = `SELECT s.key_version=3 AND f.content_digest=s.digest AND f.removed_at IS NULL
 FROM hcm_per_secret s JOIN hcm_per_archive_map a ON a.tenant_id=s.tenant_id AND a.secret_id=s.id
 JOIN hcm_file_ref f ON f.tenant_id=a.tenant_id AND f.id=a.row_id WHERE a.object_kind=$1 AND a.row_id=$2`
	var ok bool
	checkOK(t, db.QueryRowContext(t.Context(), q, p.Kind, p.Row).Scan(&ok))
	if !ok {
		t.Fatal("密钥版或原附件签发事实不符")
	}
}
