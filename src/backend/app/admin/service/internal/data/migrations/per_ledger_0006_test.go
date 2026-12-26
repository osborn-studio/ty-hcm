// 企业账面必须包含新期间和号主事实。
package migrations

import "testing"

// TestPER0006Ledger 按同企业单项变更辨别，不能把新事实视为兼容默认值。
func TestPER0006Ledger(t *testing.T) {
	db := perTimeline(t)
	seedPeriod6(t, db)
	before := ledger0004Read(t, db)
	reserveSeries6(t, db)
	ledger0004Changed(t, db, before)
	written := ledger0004Read(t, db)
	checkOK(t, execPER0004(t, db, per0006OwnerInsert, 301, 1, "first", "proof", 1))
	ledger0004Changed(t, db, written)
	// 只发生在旧表的新版本值也必须识别。
	owner := ledger0004Read(t, db)
	checkOK(t, execPER0004(t, db, `UPDATE hcm_per_policy SET version=version+1 WHERE id=$1`, 81))
	ledger0004Changed(t, db, owner)
}
