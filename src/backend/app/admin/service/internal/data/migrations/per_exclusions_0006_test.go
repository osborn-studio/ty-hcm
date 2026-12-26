// 试装同企业、同账套引用及左闭右开的多个生效轴。
package migrations

import (
	"database/sql"
	"strings"
	"testing"
)

// TestPER0006Exclusions 三种期间按当时的修订互斥，当前与已替代版可共存。
func TestPER0006Exclusions(t *testing.T) {
	db := periodTrialDB6(t)
	per0006SeedPolicies(t, db)
	checkOK(t, execPER0004(t, db, per0006RevisionWrite))
	digest := strings.Repeat("a", 64)
	checkOK(t, execPER0004(t, db, per0006SecretWrite, 71, "pay-a", "sealed-a", digest))
	checkOK(t, execPER0004(t, db, per0006SecretWrite, 72, "pay-b", "sealed-b", digest))
	per0006WriteCapacity(t, db)
	per0006WritePay(t, db)
	per0006WriteLock(t, db)
	per0006VerifyDays(t, db)
	// 有效段只允许贴边，前段回延一天与后段冲突。
	checkPeriodOverlap6(t, db)
	checkPayVersions6(t, db)
}

// checkPeriodOverlap6 试错后保持旧行不损，反查真实目录，避免误把别的冲突当作排他。
func checkPeriodOverlap6(t *testing.T, db *sql.DB) {
	const cap = `UPDATE hcm_per_capacity SET valid_until=$1 WHERE id=$2`
	const pay = `UPDATE hcm_per_pay SET valid_until=$1 WHERE id=$2`
	const lock = `UPDATE hcm_per_period_lock SET revoked_at=NULL WHERE id=$1`
	requirePER0004SQLState(t, execPER0004(t, db, cap, "2028-02-17", 82), "23P01")
	requirePER0004SQLState(t, execPER0004(t, db, pay, "2028-02-17", 92), "23P01")
	requirePER0004SQLState(t, execPER0004(t, db, lock, 101), "23P01")
	// 不因组织号相同而借用其他企业的政策。
	const amount = `UPDATE hcm_per_capacity SET limit_count=$1 WHERE id=$2`
	requirePER0004SQLState(t, execPER0004(t, db, amount, -1, 82), "23514")
	const wrong = `UPDATE hcm_per_capacity SET org_id=$1 WHERE id=$2`
	requirePER0004SQLState(t, execPER0004(t, db, wrong, 21, 82), "23503")
}
