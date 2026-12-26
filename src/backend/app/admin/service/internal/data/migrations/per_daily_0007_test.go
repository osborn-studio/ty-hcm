// 工作交接与人工跟进可交错发生，交接前件不是上一条事项号。
package migrations

import (
	"database/sql"
	"testing"
)

// workInsert7 两把业务键使用真实修订、日期和来源号。
const workInsert7 = `INSERT INTO hcm_per_handoff(id,tenant_id,book_id,revision_id,employment_id,kind,source_item,
 period_key,owner_key,instruction_key,state,payload_ref,receipt_ref,prior_id,format_code,followup_id,paid_basis_id)
 VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,$17)`

// firstWork7 约定同账同工作，原始单发与补差分开引用。
func firstWork7() []any {
	return []any{91, 1, 1, 1, 31, "PAID", "FR7.71", "D20280224", "OWNER", "PF7.71", "CONFIRMED", "pay", "ack1", nil, "PER_DAY", 71, nil}
}

// workItem7 确定本版工资明细并保留上一版事项号。
func workItem7(id, edition int, prior, work any) []any {
	row := dayItem7(id, "2028-02-24", edition, nil)
	row[10], row[15], row[16], row[19], row[21] = "WORK", "PAY", "pay", prior, work
	// 中间纯人工补充不建工作交接。
	if work == nil {
		row[10] = "MANUAL"
	}
	return row
}

// writeWork7 在同一事务先写交接再写来源和回执，检查推迟到提交。
func writeWork7(t *testing.T, db *sql.DB, item, work []any) *sql.Tx {
	tx, err := db.BeginTx(t.Context(), nil)
	checkOK(t, err)
	_, err = tx.ExecContext(t.Context(), workInsert7, work...)
	checkOK(t, err)
	_, err = tx.ExecContext(t.Context(), followup7, item...)
	checkOK(t, err)
	delivery := deliveryRow7(work[0].(int)+100, work[9].(string), item[0], work[12])
	delivery[11] = "SUCCESS"
	_, err = tx.ExecContext(t.Context(), delivery7, delivery...)
	checkOK(t, err)
	return tx
}

// TestPER0007DailyChain 中间人工补充后补差只追认上次交接，同时保留单发依据。
func TestPER0007DailyChain(t *testing.T) {
	db := perAuditDB(t)
	actionTrial7(t, db)
	bad := firstWork7()
	bad[6] = "FR7.72"
	expectCommitState(t, writeWork7(t, db, workItem7(71, 1, nil, 91), bad), "23514")
	checkOK(t, writeWork7(t, db, workItem7(71, 1, nil, 91), firstWork7()).Commit())
	// 中间版本只写跟进，不产生交接或回执。
	manual := workItem7(72, 2, 71, nil)
	manual[12] = "note"
	tx, err := db.BeginTx(t.Context(), nil)
	checkOK(t, err)
	_, err = tx.ExecContext(t.Context(), closeAction7, 71)
	checkOK(t, err)
	_, err = tx.ExecContext(t.Context(), followup7, manual...)
	checkOK(t, err)
	checkOK(t, tx.Commit())
	adjustAction7(t, db)
}

// closeAction7 只结束前件现行性。
const closeAction7 = `UPDATE hcm_per_followup SET superseded_at=now(),version=version+1 WHERE id=$1`

// adjustAction7 更正一跳过人工版本，更正二追前次更正，两次补差回查同一单发。
func adjustAction7(t *testing.T, db *sql.DB) {
	work := firstWork7()
	work[0], work[5], work[6], work[9], work[12], work[13], work[15], work[16] = 93, "ADJUST", "FR7.73", "PF7.73", "ack3", 91, 73, 91
	item := workItem7(73, 3, 72, 93)
	item[12] = "first"
	appendAction7(t, db, item, work)
	// 第二次更正的交接前件不再等于单发依据。
	work[0], work[6], work[9], work[12], work[13], work[15] = 94, "FR7.74", "PF7.74", "ack4", 93, 74
	item = workItem7(74, 4, 73, 94)
	item[12] = "second"
	appendAction7(t, db, item, work)
	verifyAction7(t, db)
}

// appendAction7 结束前件和写入本版同生效。
func appendAction7(t *testing.T, db *sql.DB, item, work []any) {
	tx := writeWork7(t, db, item, work)
	_, err := tx.ExecContext(t.Context(), closeAction7, item[19])
	checkOK(t, err)
	checkOK(t, tx.Commit())
}

// verifyAction7 核对前件分列、单发来源和历史票据保护。
func verifyAction7(t *testing.T, db *sql.DB) {
	var ok bool
	checkOK(t, db.QueryRowContext(t.Context(), `SELECT count(*)=3 AND
 count(*) FILTER(WHERE f.prior_id=$1 AND h.prior_id=$2 AND h.paid_basis_id=$2)=1 AND
 count(*) FILTER(WHERE f.prior_id=$3 AND h.prior_id=$4 AND h.paid_basis_id=$2 AND f.superseded_at IS NULL)=1
 FROM hcm_per_followup f JOIN hcm_per_handoff h ON h.id=f.handoff_id AND h.followup_id=f.id
 JOIN hcm_per_delivery d ON d.followup_id=f.id AND d.instruction_key=h.instruction_key AND d.receipt_key=h.receipt_ref`,
		72, 91, 73, 93).Scan(&ok))
	// 已确认后改写实际单发依据也必须被拒。
	if !ok {
		t.Fatal("交接前件或单发依据断链")
	}
	per0004RequireCheckRejected(t, db, `UPDATE hcm_per_handoff SET paid_basis_id=$1,version=2 WHERE id=$2`, 93, 94)
}
