// 旧附件迁出必须核对库内签发依据、真实业务起算日和既有映射，不能只信清单自报。
package migrations

import (
	"testing"
	"time"
)

// TestPER0008ArtifactProof 签发件首次迁出以库内 archive_ref 核对核准依据。
func TestPER0008ArtifactProof(t *testing.T) {
	db := batchDB(t)
	raw := []byte("synthetic-artifact-proof")
	p := archivePiece8(t, db, raw)
	v := archiveKeys8(t)
	bad := p
	bad.Proof = "forged-proof"
	if _, err := bad.stage(t.Context(), db, v, raw); err == nil {
		t.Fatal("签发件依据与库内归档凭证不符仍迁出")
	}
	_, err := p.stage(t.Context(), db, v, raw)
	checkOK(t, err)
}

// TestPER0008DueBusinessStart 到期日取已验签清单，但不得早于库内能查到的业务起算日。
func TestPER0008DueBusinessStart(t *testing.T) {
	db := batchDB(t)
	raw := []byte("synthetic-due-start")
	p := fileRef8(t, db, raw)
	start := time.Now().UTC().Add(-2 * time.Hour).Truncate(time.Second)
	checkOK(t, execPER0004(t, db, `UPDATE hcm_file_ref SET created_at=$1 WHERE id=$2`, start, p.Row))
	v := archiveKeys8(t)
	early := p
	early.Due = start.Add(-time.Minute)
	if _, err := early.stage(t.Context(), db, v, raw); err == nil {
		t.Fatal("到期日早于库内业务起算日仍迁出")
	}
	// 已到期但晚于业务起算日的旧件仍可按清单登记并封存。
	p.Due = start.Add(time.Hour)
	_, err := p.stage(t.Context(), db, v, raw)
	checkOK(t, err)
}

// TestPER0008ExistingProofDue 续跑和恢复必须与库内已登记的依据及到期日一致。
func TestPER0008ExistingProofDue(t *testing.T) {
	db := batchDB(t)
	raw := []byte("synthetic-existing-due")
	p := fileRef8(t, db, raw)
	v := archiveKeys8(t)
	_, err := p.stage(t.Context(), db, v, raw)
	checkOK(t, err)
	changed := p
	changed.Proof = "changed-proof"
	if _, err := changed.stage(t.Context(), db, v, raw); err == nil {
		t.Fatal("续跑改写核准依据仍通过")
	}
	// 到期日同样不得被续跑清单延长。
	changed = p
	changed.Due = p.Due.Add(time.Hour)
	if _, err := changed.stage(t.Context(), db, v, raw); err == nil {
		t.Fatal("续跑延长到期日仍通过")
	}
	_, err = p.stage(t.Context(), db, v, nil)
	checkOK(t, err)
}
