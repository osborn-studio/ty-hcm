// 重核号段时不得遗漏旧核准事实，也不能让用毕继续占位。
package migrations

import "testing"

// TestPER0006Recheck 以同一企业、同一计数器为依据，按退回、重核和终结语义校验。
func TestPER0006Recheck(t *testing.T) {
	db := periodTrialDB6(t)
	reserveSeries6(t, db)
	const revise = `UPDATE hcm_per_series SET verified_max=$1,max_issued=$2,state=$3 WHERE id=$4`
	checkOK(t, execPER0004(t, db, revise, 9, 6, "NORMAL", 101))
	requirePER0004SQLState(t, execPER0004(t, db, revise, 8, 6, "NORMAL", 101), "23514")
	requirePER0004SQLState(t, execPER0004(t, db, revise, 9, 10, "NORMAL", 101), "23514")
	requirePER0004SQLState(t, execPER0004(t, db, revise, 9, 6, "UNKNOWN", 101), "23514")
	// 先推进原计数器再试图沿用落后的已核值。
	checkOK(t, execPER0004(t, db, `UPDATE hcm_per_counter SET next_value=$1 WHERE policy_id=$2`, 11, 81))
	requirePER0004SQLState(t, execPER0004(t, db, revise, 9, 6, "NORMAL", 101), "23514")
	checkOK(t, execPER0004(t, db, revise, 10, 6, "NORMAL", 101))
	// 未结束的退还、错误状态和无号主的用毕均应被阻止。
	requirePER0004SQLState(t, execPER0004(t, db, per0006HoldInsert, 102, 1, 1, 101, 1, "r1", 1, "RETURNED"), "23514")
	requirePER0004SQLState(t, execPER0004(t, db, per0006HoldInsert, 102, 1, 1, 101, 1, "r1", 1, "UNKNOWN"), "23514")
	checkOK(t, execPER0004(t, db, per0006HoldInsert, 102, 1, 1, 101, 1, "r1", 1, "WAITING"))
	const finish = `UPDATE hcm_per_number_hold SET state=$1,ended_at=now() WHERE id=$2`
	requirePER0004SQLState(t, execPER0004(t, db, finish, "USED", 102), "23514")
	checkOK(t, execPER0004(t, db, finish, "RETURNED", 102))
}
