// 已签发工资片后的合法异动保留原行原期间，另立当前有效片，签发覆盖校验不放宽。
package migrations

import (
	"database/sql"
	"strings"
	"testing"
)

// exitSlice9 建立覆盖整个签发片的开放工作主号、二月原片和对应待遇。
func exitSlice9(t *testing.T) *sql.DB {
	t.Helper()
	db := periodTrialDB6(t)
	// 触发器和函数按正式安装顺序补齐，写入仍走真实约束。
	mustExec(t, db, actionGuardDDL)
	mustExec(t, db, integrityGuardDDL)
	checkOK(t, execPER0004(t, db, per0006HistoryOwnerInsert, 1, "C1", "P2", 1, per0006HistoryOwnerFixture))
	const uses = `[{"id":155,"employment_id":31,"owner_id":171,"role":"WORK","valid_from":"2028-02-01","valid_until":null,"replaced_by":null}]`
	checkOK(t, execPER0004(t, db, per0006HistoryUseInsert, 1, "C1", 11, 1, 1, uses))
	checkOK(t, execPER0004(t, db, per0006RevisionWrite))
	seedHistoricFiles5(t, db)
	per0006SeedPolicies(t, db)
	digest := strings.Repeat("d", 64)
	checkOK(t, execPER0004(t, db, per0006SecretWrite, 71, "proof-71", "sealed-71", digest))
	checkOK(t, execPER0004(t, db, per0006PayWrite, 91, 1, 71, "2028-02-01", nil))
	checkOK(t, execPER0004(t, db, per0006HistoryProofInsert, 1, 1, 78, 91, 155, 1, `{"segment":41}`, digest))
	return db
}

// TestPERExitSlice0009 原地缩短整笔回滚，保留原期间另立当前片可通过，越界新证仍被拒。
func TestPERExitSlice0009(t *testing.T) {
	db := exitSlice9(t)
	// 原地缩短原行会让已签发的整片越界，提交时整笔回滚。
	const shrink = `UPDATE hcm_per_staff_use SET valid_until='2028-02-10',version=version+1 WHERE id=155`
	requirePER0004SQLState(t, execPER0004(t, db, shrink), "23514")
	// 报告的做法：原行原期间不动，只退出当前版本并另立截止到实际日期的当前片。
	tx, err := db.BeginTx(t.Context(), nil)
	checkOK(t, err)
	const retire = `UPDATE hcm_per_staff_use SET replaced_by=4,version=version+1 WHERE id=155`
	_, err = tx.ExecContext(t.Context(), retire)
	checkOK(t, err)
	const next = `INSERT INTO hcm_per_staff_use
 (id,tenant_id,company_key,person_id,employment_id,owner_id,role,valid_from,valid_until,origin_book_id,revision_id,replaced_by)
 VALUES(156,1,'C1',11,31,171,'WORK','2028-02-01','2028-02-10',1,4,NULL)`
	_, err = tx.ExecContext(t.Context(), next)
	checkOK(t, err)
	checkOK(t, tx.Commit())
	verifyExitSlice9(t, db)
}

// verifyExitSlice9 原签发仍指向原版，另立后的越界新证仍被同一覆盖校验拒绝。
func verifyExitSlice9(t *testing.T, db *sql.DB) {
	var use int64
	checkOK(t, db.QueryRowContext(t.Context(), `SELECT use_id FROM hcm_per_slice_proof WHERE slice_id=78`).Scan(&use))
	if use != 155 {
		t.Fatal("签发引用被改写")
	}
	const beyond = `INSERT INTO hcm_per_slice(id,tenant_id,book_id,batch_id,ordinal,segment_id,segment_version,from_day,until_day,
 primary_book_id,basis_ids,source_ref,row_digest,snapshot_ref)
 VALUES(79,1,1,72,2,41,1,'2028-02-11','2028-02-16',1,'[51]','revision-2',repeat('e',64),'sealed-snapshot')`
	checkOK(t, execPER0004(t, db, beyond))
	proof := `INSERT INTO hcm_per_slice_proof
 (tenant_id,book_id,slice_id,pay_id,use_id,revision_id,source_rows,basis_digest)
 VALUES(1,1,79,91,156,1,$1,$2)`
	requirePER0004SQLState(t, execPER0004(t, db, proof, `{"segment":41}`, strings.Repeat("f", 64)), "23514")
}
