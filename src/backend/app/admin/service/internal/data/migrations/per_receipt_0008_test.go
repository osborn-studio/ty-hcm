// 下游的逐项回执键用于去重，交接只保存实际回执引用。两者要分开核实。
package migrations

import (
	"database/sql"
	"testing"
)

// TestPER0008DailyReceipt 原指令号、目标和引用一致时允许与编号不同，错误引用即使与编号相同也不能通过。
func TestPER0008DailyReceipt(t *testing.T) {
	db := perAccessDB(t)
	readyWork8(t, db)
	seedOtherProofs8(t, db)
	seedRoleProof8(t, db)
	writeDailyReceipt8(t, db, "line-key", "ack1")
	checkCutover8(t, db, nil)
	// 同一事项错指令、空回执键或错引用都不能放行。
	gap := map[string]int64{"DAILY_RECEIPT": 1}
	mustExec(t, db, `UPDATE hcm_per_delivery SET receipt_key='ack1',receipt_ref='wrong' WHERE id=191`)
	checkCutover8(t, db, gap)
	mustExec(t, db, `UPDATE hcm_per_delivery SET receipt_key='',receipt_ref='ack1' WHERE id=191`)
	checkCutover8(t, db, gap)
	mustExec(t, db, `UPDATE hcm_per_delivery SET receipt_key='ack1',instruction_key='other' WHERE id=191`)
	checkCutover8(t, db, gap)
	mustExec(t, db, `UPDATE hcm_per_delivery SET instruction_key='PF7.71',receipt_ref=NULL WHERE id=191`)
	checkCutover8(t, db, gap)
	mustExec(t, db, `UPDATE hcm_per_delivery SET receipt_ref='ack1',target_ref='' WHERE id=191`)
	checkCutover8(t, db, gap)
}

// writeDailyReceipt8 沿用原逐日事项和成功回执，在同一事务保存下游的两个独立值。
func writeDailyReceipt8(t *testing.T, db *sql.DB, key, ref string) {
	t.Helper()
	tx, err := db.BeginTx(t.Context(), nil)
	checkOK(t, err)
	_, err = tx.ExecContext(t.Context(), followup7, workItem7(71, 1, nil, 91)...)
	checkOK(t, err)
	_, err = tx.ExecContext(t.Context(), workInsert7, firstWork7()...)
	checkOK(t, err)
	_, err = tx.ExecContext(t.Context(), delivery7, workReceipt8(191, "PF7.71", 71, key)...)
	checkOK(t, err)
	// 模拟投递完成后，将受控引用和编号分别持久化。
	_, err = tx.ExecContext(t.Context(), `UPDATE hcm_per_delivery SET receipt_ref=$1 WHERE id=191`, ref)
	checkOK(t, err)
	checkOK(t, tx.Commit())
}
