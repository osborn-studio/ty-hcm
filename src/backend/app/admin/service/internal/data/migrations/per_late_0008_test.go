// 隔离记录已提交后仍要复查文件别名，不能误删后来出现的合法引用。
package migrations

import (
	"database/sql"
	"testing"
)

// TestPER0008LateReference 在首轮核查后插入第二引用，保持原文与映射均隔离。
func TestPER0008LateReference(t *testing.T) {
	db := batchDB(t)
	raw := []byte("synthetic-shared-source")
	p := archivePiece8(t, db, raw)
	v := archiveKeys8(t)
	f := legacyFile8(t, db, p, raw)
	if !p.exclusive(t.Context(), db, f) {
		t.Fatal("初始单件引用异常")
	}
	id, err := p.stage(t.Context(), db, v, raw)
	checkOK(t, err)
	// 建立同一文件的额外修订引用，迫使清除前重新核验。
	insertAlias8(t, db, p)
	if p.finishMove(t.Context(), db, v, moveRequest8{f, id}) == nil {
		t.Fatal("清理未复核新增引用")
	}
	assertAlias8(t, f, p)
	assertArchive8(t, db, p, raw)
}

// assertAlias8 原文件仍须可以用原摘要核实。
func assertAlias8(t *testing.T, f archiveFile8, p PERPiece) {
	t.Helper()
	left, err := f.read()
	if err != nil || archiveDigest(left) != p.Digest {
		t.Fatal("误删共享原件")
	}
}

// insertAlias8 只增加原件的新引用，不改变第一次核验的任何数据。
func insertAlias8(t *testing.T, db *sql.DB, p PERPiece) {
	t.Helper()
	const q = `INSERT INTO hcm_file_ref(id,tenant_id,book_id,revision_id,slot_key,file_id,file_version,content_digest,coverage)
 VALUES(99,$1,$2,1,'PER_png',$3,$4,$5,'{"version":1}')`
	checkOK(t, execPER0004(t, db, q, p.Tenant, p.Book, p.File, p.Version, p.Digest))
}
