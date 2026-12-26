// 旧月件仍按原入口写入，新格式不能借修改历史回执补造。
package migrations

import "testing"

// TestPER0007LegacyHandoff 保留两把业务键、旧回执及三项扩展的兼容默认值。
func TestPER0007LegacyHandoff(t *testing.T) {
	db := perTimeline(t)
	mustExec(t, db, perHandoffRow+perPayrollHandoff)
	checkOK(t, execPER0004(t, db, `UPDATE hcm_per_handoff SET state=$1,receipt_ref=$2,version=2 WHERE id=$3`, "CONFIRMED", "ACK", 1))
	var unchanged bool
	checkOK(t, db.QueryRowContext(t.Context(), `SELECT format_code=$1 AND followup_id IS NULL AND paid_basis_id IS NULL
 AND receipt_ref=$2 AND version=2 AND instruction_key=$3 AND period_key=$4 FROM hcm_per_handoff WHERE id=$5`,
		"LEGACY", "ACK", "H1", "202802", 1).Scan(&unchanged))
	// 旧回执与逐日行分开，不按编号或月份猜测。
	if !unchanged {
		t.Fatal("旧交接格式或已确认依据改变")
	}
	per0004RequireCheckRejected(t, db, `UPDATE hcm_per_handoff SET format_code=$1,version=3 WHERE id=$2`, "PER_DAY", 1)
	per0004RequireCheckRejected(t, db, `UPDATE hcm_per_handoff SET followup_id=$1,version=3 WHERE id=$2`, 71, 1)
	per0004RequireCheckRejected(t, db, `UPDATE hcm_per_handoff SET paid_basis_id=$1,version=3 WHERE id=$2`, 71, 1)
}
