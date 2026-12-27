// 存量核对从原件起步，不能只看已经写入的链接。
package migrations

import (
	"database/sql"
	"testing"
)

// TestPERGrantInventory 三类存量各缺一项，受托人有独立证明也不能借用失效的委托人。
func TestPERGrantInventory(t *testing.T) {
	db := perAccessDB(t)
	readyWork8(t, db)
	checkCutover8(t, db, map[string]int64{"GRANT": 3})
	seedOtherProofs8(t, db)
	// 原分配缺证，委托人也没有覆盖该期间的其他授权。
	checkCutover8(t, db, map[string]int64{"GRANT": 2})
	seedRoleProof8(t, db)
	checkCutover8(t, db, nil)
	mustExec(t, db, `UPDATE hcm_per_grant_basis SET kind='PENDING',state='PENDING' WHERE id=901`)
	checkCutover8(t, db, map[string]int64{"GRANT": 2})
	mustExec(t, db, `UPDATE hcm_per_grant_basis SET kind='INDEPENDENT',state='INDEPENDENT',binding_id=2 WHERE id=901`)
	checkCutover8(t, db, map[string]int64{"GRANT": 2})
	// 只有本账套、当事人、批准来源都完整才能通过。
	mustExec(t, db, `UPDATE hcm_per_grant_basis SET binding_id=1 WHERE id=901;
 UPDATE hcm_person_binding SET ended_at='2027-02-01' WHERE id=2`)
	checkCutover8(t, db, map[string]int64{"GRANT": 1})
}

// seedOtherProofs8 原样保留同号的三张表，先补两份独立依据和真实成员绑定。
func seedOtherProofs8(t *testing.T, db *sql.DB) {
	t.Helper()
	mustExec(t, db, `UPDATE hcm_assignment SET binding_id=1 WHERE id=1`)
	const at = "2027-01-01 00:00:00+00"
	checkOK(t, execPER0004(t, db, per0007GrantWrite, 902, "INDEPENDENT", 1, "DIRECT_GRANT", 1, nil, "D-2", at, "INDEPENDENT"))
	checkOK(t, execPER0004(t, db, per0007GrantWrite, 903, "INDEPENDENT", 1, "DELEGATION", 2, nil, "DG-3", at, "INDEPENDENT"))
}

// seedRoleProof8 业务角色独立证据不代表另两张原件。
func seedRoleProof8(t *testing.T, db *sql.DB) {
	t.Helper()
	checkOK(t, execPER0004(t, db, per0007GrantWrite, 901, "INDEPENDENT", 1, "ASSIGNMENT", 1, nil, "A-1", "2027-01-01 00:00:00+00", "INDEPENDENT"))
}
