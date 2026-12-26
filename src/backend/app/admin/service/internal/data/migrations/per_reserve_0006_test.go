// 已发号码、预留修订和永久号主不得在号段内错配。
package migrations

import (
	"database/sql"
	"testing"
)

// reserveSeries6 复用已有计数器，不登记另一套水位。
func reserveSeries6(t *testing.T, db *sql.DB) {
	var counter int64
	checkOK(t, db.QueryRowContext(t.Context(), `SELECT id FROM hcm_per_counter WHERE policy_id=$1`, 81).Scan(&counter))
	checkOK(t, execPER0004(t, db, per0006SeriesInsert, 101, 1, counter, 81, 1))
}

// TestPER0006ReservationGuard 号段边界、用毕号主和原单身份同时约束。
func TestPER0006ReservationGuard(t *testing.T) {
	db := periodTrialDB6(t)
	reserveSeries6(t, db)
	const update = `UPDATE hcm_per_series SET prefix=$1,verified_max=$2,max_issued=$3 WHERE id=$4`
	requirePER0004SQLState(t, execPER0004(t, db, update, "aca", 6, 0, 101), "23514")
	requirePER0004SQLState(t, execPER0004(t, db, update, "ACA", -1, 0, 101), "23514")
	requirePER0004SQLState(t, execPER0004(t, db, update, "ACA", 0, 100000, 101), "23514")
	requirePER0004SQLState(t, execPER0004(t, db, update, "ACA", 0, 99999, 101), "23514")
	checkOK(t, execPER0004(t, db, update, "ACA", 99999, 99999, 101))
	requirePER0004SQLState(t, execPER0004(t, db, update, "ACA", 99999, 99998, 101), "23514")
	// 用毕不得省略原号主，也不能引用另一张原单。
	requirePER0004SQLState(t, execPER0004(t, db, per0006HoldInsert, 102, 1, 1, 101, 1, "r1", 1, "USED"), "23514")
	requirePER0004SQLState(t, execPER0004(t, db, per0006HoldInsert, 102, 1, 2, 101, 1, "r1", 1, "RESERVED"), "23503")
	checkOK(t, execPER0004(t, db, per0006HoldInsert, 102, 1, 1, 101, 1, "r1", 1, "RESERVED"))
	checkOK(t, execPER0004(t, db, per0006OwnerInsert, 301, 1, "first", "proof", 1))
	checkOK(t, execPER0004(t, db, `UPDATE hcm_per_number_hold SET state='USED',owner_id=$1,ended_at=now() WHERE id=$2`, 301, 102))
}
