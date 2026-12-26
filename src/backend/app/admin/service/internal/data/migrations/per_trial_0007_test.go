// 审批、资料和期间保护先行，新增关系仅在隔离库中试装。
package migrations

import (
	"database/sql"
	_ "embed"
	"testing"
)

// actionReferences 在兼容扩展阶段只供试装，不接入正式安装。
//
//go:embed per_action_references.sql
var actionReferences string

// actionTrial7 为没有工作的报到和已有工作的交接复用相同约束。
func actionTrial7(t *testing.T, db *sql.DB) {
	seed0004Memberships(t, db)
	mustExec(t, db, perDocketReferences)
	mustExec(t, db, materialReferences)
	mustExec(t, db, periodReferences)
	mustExec(t, db, actionReferences)
	mustExec(t, db, actionReferences)
}

// TestPER0007NoWork 没有雇佣也能跟进实到和考勤，绝不能登记工作交接。
func TestPER0007NoWork(t *testing.T) {
	db := perRevisionDB(t)
	seedPERAudit(t, db)
	actionTrial7(t, db)
	const report = `INSERT INTO hcm_per_arrival (id,tenant_id,book_id,case_id,revision_id,episode_key,fact_no,
 member_id,binding_id,actor_key,command_id,kind,actual_day,proof_ref,basis_digest)
 VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,repeat($15::text,64))`
	checkOK(t, execPER0004(t, db, report, 51, 1, 1, 1, 1, "episode", 1, 1, 1, "actor", 1, "REPORT", "2028-02-24", "proof", "b"))
	row := dayItem7(71, "2028-02-24", 1, nil)
	row[10], row[13], row[14] = "ARRIVAL", 51, nil
	// 实到投递引用事项，两表的稳定号在提交时核对。
	pairAction7(t, db, row, deliveryRow7(81, "PF7.71", 71, nil))
	checkArrivalOnly7(t, db)
}

// pairAction7 同事务写入投递与跟进，允许引用在提交前补齐。
func pairAction7(t *testing.T, db *sql.DB, item, delivery []any) {
	tx, err := db.BeginTx(t.Context(), nil)
	checkOK(t, err)
	_, err = tx.ExecContext(t.Context(), followup7, item...)
	checkOK(t, err)
	_, err = tx.ExecContext(t.Context(), delivery7, delivery...)
	checkOK(t, err)
	checkOK(t, tx.Commit())
}

// checkArrivalOnly7 反查关联并尝试伪造没有工作的投递和事项。
func checkArrivalOnly7(t *testing.T, db *sql.DB) {
	var ok bool
	checkOK(t, db.QueryRowContext(t.Context(), `SELECT count(*)=1 AND NOT EXISTS(SELECT FROM hcm_per_employment)
 AND NOT EXISTS(SELECT FROM hcm_per_handoff) FROM hcm_per_arrival a JOIN hcm_per_followup f ON f.arrival_id=a.id
 JOIN hcm_per_delivery d ON d.followup_id=f.id WHERE d.instruction_key=$1 AND f.employment_id IS NULL
 AND f.handoff_id IS NULL AND f.from_day=a.actual_day AND f.kind=$2`, "PF7.71", "ATTENDANCE").Scan(&ok))
	// 不按报到号伪造工作。
	if !ok {
		t.Fatal("无工作报到关联不完整")
	}
	bad := dayItem7(72, "2028-02-25", 1, nil)
	bad[10], bad[13], bad[14] = "WORK", 51, nil
	per0004RequireCheckRejected(t, db, followup7, bad...)
	per0004RequireCheckRejected(t, db, delivery7, deliveryRow7(82, "PF7.72", nil, nil)...)
	per0004RequireCheckRejected(t, db, `UPDATE hcm_per_delivery SET instruction_key=$1 WHERE id=$2`, "PF7.72", 81)
}
