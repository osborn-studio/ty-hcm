// 号段和领用记录须在用毕时指向同一公司的永久号主。
package migrations

import "testing"

// TestPER0006SeriesOwner 不允许跨公司取号，也不能经由更改公司让旧归属失效。
func TestPER0006SeriesOwner(t *testing.T) {
	db := periodTrialDB6(t)
	reserveSeries6(t, db)
	checkOK(t, execPER0004(t, db, per0006HistoryOwnerInsert, 1, "company-b", "P2", 1, per0006HistoryOwnerFixture))
	checkOK(t, execPER0004(t, db, per0006HoldInsert, 102, 1, 1, 101, 1, "r1", 1, "RESERVED"))
	const use = `UPDATE hcm_per_number_hold SET owner_id=$1,state='USED',ended_at=now() WHERE id=$2`
	requirePER0004SQLState(t, execPER0004(t, db, use, 171, 102), "23514")
	checkOK(t, execPER0004(t, db, per0006OwnerInsert, 301, 1, "P1", "proof", 1))
	checkOK(t, execPER0004(t, db, use, 301, 102))
	requirePER0004SQLState(t, execPER0004(t, db, `UPDATE hcm_per_series SET company_key=$1 WHERE id=$2`, "company-b", 101), "23514")
}
