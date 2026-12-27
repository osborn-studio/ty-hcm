// 模拟先恢复记录再启用触发器。目录与账面许可一致时仍要核对真实引用。
package migrations

import (
	"database/sql"
	"errors"
	"testing"
)

// recoveryTx9 仅在合成恢复事务内停用行触发器，事务结束自动恢复原设置。
func recoveryTx9(t *testing.T, db *sql.DB) *sql.Tx {
	t.Helper()
	tx := seatTx9(t, db)
	_, err := tx.ExecContext(t.Context(), "SET LOCAL session_replication_role = replica")
	checkOK(t, err)
	return tx
}

// isolatedRestart9 从恢复后实账签发许可，要求受控入口与普通重启都隔离错误事实。
func isolatedRestart9(t *testing.T, db *sql.DB, state, name string) {
	t.Helper()
	before := signGuard9(t, db)
	create := func() error { t.Fatal("已切换目录不可重建"); return nil }
	if err := PreparePER(t.Context(), db, before, create); !errors.Is(err, errPERGate) {
		t.Errorf("错误恢复仍允许受控重启，得到 %v", err)
	}
	checkGuardError9(t, Apply(t.Context(), db), state, name)
	requirePER0003SameFingerprint(t, before.Created, guardFingerprint9(t, db))
}

// TestPER0009OrphanSecret 空人员表恢复一条有明确人员号的密封资料，外键本身保持启用。
func TestPER0009OrphanSecret(t *testing.T) {
	db := perRevisionDB(t)
	checkOK(t, applyPERGuard(t.Context(), db))
	tx := recoveryTx9(t, db)
	seatWrite9(t, tx, per0006SecretWrite, 71, "missing", "sealed", per0007Digest)
	checkOK(t, tx.Commit())
	isolatedRestart9(t, db, "23503", "fk_per_secret_person_id")
	requireRollbackRows9(t, db, `SELECT count(*)=1 FROM hcm_per_secret WHERE id=$1 AND person_id=$2`, 71, 11)
}

// TestPER0009OrphanPolicy 缺少政策的计数器不能因反查不到政策行而漏过。
func TestPER0009OrphanPolicy(t *testing.T) {
	db := orgDB(t)
	preparePER0009(t, db)
	checkOK(t, applyPERGuard(t.Context(), db))
	tx := recoveryTx9(t, db)
	const insert = `INSERT INTO hcm_per_counter(tenant_id,id,series_key,next_value,policy_id) VALUES(1,3,'permanent',1,$1)`
	seatWrite9(t, tx, insert, 999)
	checkOK(t, tx.Commit())
	isolatedRestart9(t, db, "23503", "fk_per_counter_policy")
	requireRollbackRows9(t, db, `SELECT count(*)=1 FROM hcm_per_counter WHERE policy_id=$1`, 999)
}

// TestPER0009ForgedRestart 伪造核准状态缺少复核人，不允许被采用或重新放行。
func TestPER0009ForgedRestart(t *testing.T) {
	db := policyPair9(t, "2028-02-01")
	tx := recoveryTx9(t, db)
	seatWrite9(t, tx, `UPDATE hcm_per_policy SET checker_binding_id=NULL WHERE id=$1`, 3)
	checkOK(t, tx.Commit())
	t.Run("采用", func(t *testing.T) {
		const insert = `INSERT INTO hcm_per_counter(tenant_id,id,series_key,next_value,policy_id) VALUES(1,3,'permanent',1,$1)`
		policyCheck9{t, db}.expectState(insert, "23514", 3)
	})
	isolatedRestart9(t, db, "23514", "ck_per_policy_record")
	requireRollbackRows9(t, db, `SELECT count(*)=1 FROM hcm_per_policy WHERE id=$1 AND checker_binding_id IS NULL`, 3)
}

// TestPER0009SeatRestart 同版切片换单位必须隔离，已按原条款正常提前释放的历史可以重启。
func TestPER0009SeatRestart(t *testing.T) {
	db := seatBoundaryDB9(t)
	seedPERAudit(t, db)
	seed0004Memberships(t, db)
	perApproveBasis(t, db)
	approveSeats9(t, db)
	applySeats9(t, db)
	// 先验证正常的二次流转，不可强求原始版本与现状完全相等。
	const release = `UPDATE hcm_per_seat SET state='RELEASED',version=version+1,released_at=now(),
 release_ref='R72', valid_until=$1 WHERE id=$2`
	checkOK(t, execPER0004(t, db, release, "2028-02-07", 72))
	checkOK(t, Apply(t.Context(), db))
	tx := recoveryTx9(t, db)
	seatWrite9(t, tx, `UPDATE hcm_per_seat SET unit_key=$1 WHERE id=$2`, "U2", 73)
	checkOK(t, tx.Commit())
	isolatedRestart9(t, db, "23514", "ck_per_seat_evidence")
	requireRollbackRows9(t, db, `SELECT count(*)=1 FROM hcm_per_seat WHERE id=$1 AND unit_key=$2`, 73, "U2")
}

// TestPER0009ReferenceList 在目录中逐项核对固定复验清单，列顺序、租户和账套均须一致。
func TestPER0009ReferenceList(t *testing.T) {
	db := orgDB(t)
	checkOK(t, applyPERGuard(t.Context(), db))
	// 仅以文字比对，不执行目录生成的语句。源列和目标列按外键中的顺序成对展开。
	const query = `WITH keys AS (
 SELECT k.conname,c.relname src,p.relname dst,string_agg('r.'||a.attname,',' ORDER BY i.n) lhs,
 string_agg('p.'||b.attname,',' ORDER BY i.n) rhs FROM pg_constraint k
 JOIN pg_class c ON c.oid=k.conrelid JOIN pg_class p ON p.oid=k.confrelid
 CROSS JOIN LATERAL generate_subscripts(k.conkey,1) i(n)
 JOIN pg_attribute a ON a.attrelid=c.oid AND a.attnum=k.conkey[i.n]
 JOIN pg_attribute b ON b.attrelid=p.oid AND b.attnum=k.confkey[i.n]
 WHERE k.connamespace=current_schema()::regnamespace AND k.contype='f' AND c.relname ~ '^hcm_per_'
 GROUP BY k.conname,c.relname,p.relname)
 SELECT count(*)=291 AND bool_and(strpos($1,format('FROM %s r WHERE (%s) IS NOT NULL
   AND NOT EXISTS (SELECT FROM %s p WHERE (%s)=(%s))) THEN %L',src,lhs,dst,rhs,lhs,conname))>0) FROM keys`
	requireRollbackRows9(t, db, query, referenceCheckDDL)
}
