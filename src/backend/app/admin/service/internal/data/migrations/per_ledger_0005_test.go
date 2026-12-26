// 资料发生变化时必须只影响所属企业的账面。
package migrations

import "testing"

// TestPER0005Ledger 旧企业及其余企业都在，不能因新表不在旧查询内遗漏变化。
func TestPER0005Ledger(t *testing.T) {
	db := perAuditDB(t)
	before := ledger0004Read(t, db)
	seedPurposes5(t, db)
	ledger0004Changed(t, db, before)
	// 密文记录不变，仅切换资料有效期也必须被盘点识别。
	written := ledger0004Read(t, db)
	checkOK(t, execPER0004(t, db, `UPDATE hcm_per_profile SET active_until=active_from+interval '1 day',version=version+1 WHERE tenant_id=$1 AND id=$2`, 1, 3))
	ledger0004Changed(t, db, written)
}
