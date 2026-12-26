// 冻结时区分受理序和核准号，旧预约须能落在整期稳定额度内。
package migrations

import "testing"

// TestPER0008SeatCoverage 已预留的单位不能仅凭同名岗位或工号上界放行。
func TestPER0008SeatCoverage(t *testing.T) {
	db := perAccessDB(t)
	seedWorkChain8(t, db)
	// 真实受理序可以高于发号上界，但不得超过号段受理水位。
	checkOK(t, execPER0004(t, db, `UPDATE hcm_per_series SET last_seq=$1 WHERE id=$2`, 2, 11))
	checkOK(t, execPER0004(t, db, per0006HoldInsert, 102, 1, 2, 11, 2, "accept-2", 2, "RESERVED"))
	mustExec(t, db, perSeatRow+perHeldSeat)
	requireWorkGaps8(t, db, 1, nil)
	// 任职和预约共用额度，低于已占单位的核准数必须阻止切换。
	checkOK(t, execPER0004(t, db, `UPDATE hcm_per_capacity SET limit_count=$1 WHERE id=$2`, 0, 81))
	requireWorkGaps8(t, db, 1, map[string]int64{"SEAT": 1})
	// 同名岗位来自其他雇主不能抵充岗位证明。
	checkOK(t, execPER0004(t, db, `UPDATE hcm_per_post_version SET employer_key=$1 WHERE id=$2`, "other", 2))
	requireWorkGaps8(t, db, 1, map[string]int64{"SEAT": 1, "POST": 1})
}
