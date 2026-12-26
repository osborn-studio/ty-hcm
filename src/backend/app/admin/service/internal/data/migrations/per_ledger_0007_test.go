// 升级时新增列只能折算默认值，新增事实应被盘点识别。
package migrations

import "testing"

// TestPER0007Ledger 在相同企业内依次改变跟进、投递和工作来源。
func TestPER0007Ledger(t *testing.T) {
	db := perAuditDB(t)
	before := ledger0004Read(t, db)
	checkOK(t, execPER0004(t, db, followup7, dayItem7(71, nil, 1, nil)...))
	ledger0004Changed(t, db, before)
	item := ledger0004Read(t, db)
	checkOK(t, execPER0004(t, db, delivery7, deliveryRow7(81, "PF7.71", 71, nil)...))
	ledger0004Changed(t, db, item)
	// 旧表中的非空报到键也必须影响摘要。
	sent := ledger0004Read(t, db)
	checkOK(t, execPER0004(t, db, `UPDATE hcm_per_employment SET episode_key=$1 WHERE id=$2`, "episode", 31))
	ledger0004Changed(t, db, sent)
}
