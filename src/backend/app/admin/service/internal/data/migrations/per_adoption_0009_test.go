// 采用政策和作废政策应双向互斥，切换前的引用仍能按原编号追溯。
package migrations

import (
	"database/sql"
	"testing"
)

// TestPER0009PolicyAdoption 先完成合法的同日起换版，再从各引用列尝试挂回旧版。
func TestPER0009PolicyAdoption(t *testing.T) {
	db := policyReferences9(t)
	checkPER0009Replacement(t, db)
	// 同一插入改用核准后继应成功，排除外键或旧数据本身无效。
	const counter = `INSERT INTO hcm_per_counter(tenant_id,id,series_key,next_value,policy_id)
 VALUES($1,$2,$3,$4,$5)`
	t.Run("新增计数器", func(t *testing.T) { policyCheck9{t, db}.expectState(counter, "23514", 1, 99, "other", 1, 3) })
	checkOK(t, execPER0004(t, db, counter, 1, 100, "accepted", 1, 4))
	rejectPolicyLinks9(t, db)
	// 既有 LEGACY 引用正常推进，改用新核准版本后不能转回旧版。
	tx := seatTx9(t, db)
	seatWrite9(t, tx, `UPDATE hcm_per_counter SET next_value=$1 WHERE policy_id=$2`, 8, 81)
	seatWrite9(t, tx, `UPDATE hcm_per_series SET verified_max=$1,max_issued=$1 WHERE id=$2`, 7, 11)
	checkOK(t, tx.Commit())
	checkOK(t, Apply(t.Context(), db))
	rejectInactivePolicy9(t, db)
}

// policyReferences9 使用旧版号段、薪资、岗位及编制，先证明旧链可按原值切换。
func policyReferences9(t *testing.T) *sql.DB {
	t.Helper()
	db := orgDB(t)
	per0006SeedChain(t, db)
	seed0004Memberships(t, db)
	seedPERSeries(t, db)
	per0006WriteCapacity(t, db)
	per0006WritePay(t, db)
	per0006WriteLock(t, db)
	// 已有关联在切换时以 LEGACY 保留，不自动提升成已核。
	checkOK(t, execPER0004(t, db, per0006SeriesInsert, 11, 1, 1, 81, 1))
	checkOK(t, execPER0004(t, db, per0004RegistrationInsert, 12, 1, "reg", "sub", 1, 1, seatDigest9, 1, "ACCEPTED"))
	seedLinkedPost9(t, db)
	checkOK(t, applyPERGuard(t.Context(), db))
	return db
}

// seedLinkedPost9 取同一组织的实际版本，保留岗位和额度企业归属。
func seedLinkedPost9(t *testing.T, db *sql.DB) {
	t.Helper()
	const position = `INSERT INTO sys_positions(id,tenant_id,name,code,org_unit_id) VALUES($1,$2,$3,$4,$1)`
	checkOK(t, execPER0004(t, db, position, 11, 1, "合成岗位", "P11"))
	const post = `INSERT INTO hcm_per_post_version
 (id,tenant_id,policy_id,company_key,employer_key,book_id,org_id,org_version_id,department_id,position_key,
 position_id,location_key,quota_key,valid_from,valid_until)
 SELECT $1,tenant_id,$2,$3,$3,$4,org_id,id,org_id,$5,org_id,$6,$7,valid_from,valid_until
 FROM hcm_org_version WHERE tenant_id=$8 AND org_id=$9`
	checkOK(t, execPER0004(t, db, post, 13, 61, "C1", 1, "P11", "W11", "Q1", 1, 11))
}

// rejectPolicyLinks9 每个外键都有真实目标行，错误码只允许为政策状态冲突。
func rejectPolicyLinks9(t *testing.T, db *sql.DB) {
	t.Helper()
	cases := map[string]string{
		"计数器":  `UPDATE hcm_per_counter SET policy_id=$1 WHERE id=100`,
		"号段":   `UPDATE hcm_per_series SET policy_id=$1 WHERE id=11`,
		"登记模板": `UPDATE hcm_per_registration SET template_id=$1 WHERE id=12`,
		"岗位":   `UPDATE hcm_per_post_version SET policy_id=$1 WHERE id=13`,
		"岗位后继": `UPDATE hcm_per_post_version SET replaced_by=$1 WHERE id=13`,
		"编制":   `UPDATE hcm_per_capacity SET policy_id=$1 WHERE id=83`,
		"编制后继": `UPDATE hcm_per_capacity SET superseded_by=$1 WHERE id=83`,
		"待遇":   `UPDATE hcm_per_pay SET policy_id=$1 WHERE id=93`,
		"闭锁":   `UPDATE hcm_per_period_lock SET policy_id=$1 WHERE id=102`,
	}
	// 每个子例独立断言，避免第一个失败掩盖其他引用入口。
	for name, query := range cases {
		t.Run(name, func(t *testing.T) { policyCheck9{t, db}.expectState(query, "23514", 3) })
	}
}

// rejectInactivePolicy9 重装后依然禁止新采用未核准版本，原引用不被覆盖。
func rejectInactivePolicy9(t *testing.T, db *sql.DB) {
	t.Helper()
	const update = `UPDATE hcm_per_counter SET policy_id=$1 WHERE id=$2`
	insertPER0009(t, db, perPolicy0009{id: 5, key: "later", from: "2028-04-01", state: "REQUESTED"})
	policyCheck9{t, db}.expectState(update, "23514", 5, 100)
	checkOK(t, execPER0004(t, db, perConfirm0009, "DECLINED", 2, "2028-03-20", 1, 5, "REQUESTED"))
	policyCheck9{t, db}.expectState(update, "23514", 5, 100)
	policyCheck9{t, db}.expectState(update, "23514", 81, 100)
	requireRollbackRows9(t, db, `SELECT count(*)=1 FROM hcm_per_counter WHERE id=$1 AND policy_id=$2`, 100, 4)
}

// TestPER0009PolicyRace 采用未提交时，另一连接不得取得作废所需的行锁。
func TestPER0009PolicyRace(t *testing.T) {
	db := orgDB(t)
	preparePER0009(t, db)
	checkOK(t, applyPERGuard(t.Context(), db))
	insertPER0009(t, db, perPolicy0009{id: 3, key: "race", from: "2028-03-01", state: "REQUESTED"})
	confirmPER0009(t, db, 3)
	// 单独的外键键共享锁不足以阻止状态更新。这里验证非键更新也必须等待。
	tx := seatTx9(t, db)
	seatWrite9(t, tx, per0006CapacityWrite, 81, 1, "C1", 11, "P11", "Q1", 3, 3, "2028-03-01", nil)
	const conflict = `SELECT id FROM hcm_per_policy WHERE tenant_id=$1 AND id=$2 FOR NO KEY UPDATE NOWAIT`
	policyCheck9{t, db}.expectState(conflict, "55P03", 1, 3)
	checkOK(t, tx.Commit())
	policyCheck9{t, db}.expectState(perVoid0009, "23514", "VOIDED", "2028-03-02", 1, 3)
}

// TestPER0009AdoptionRestore 模拟恢复时先装载旧引用再启用触发器，目录相同仍须隔离。
func TestPER0009AdoptionRestore(t *testing.T) {
	db := orgDB(t)
	preparePER0009(t, db)
	checkOK(t, applyPERGuard(t.Context(), db))
	checkPER0009Replacement(t, db)
	// 仅在合成恢复事务内模拟先装数据，提交后自动恢复原连接设置。
	tx := seatTx9(t, db)
	_, err := tx.ExecContext(t.Context(), "SET LOCAL session_replication_role = replica")
	checkOK(t, err)
	seatWrite9(t, tx, per0006CapacityWrite, 81, 1, "C1", 11, "P11", "Q1", 3, 3, "2028-03-01", nil)
	checkOK(t, tx.Commit())
	before := guardFingerprint9(t, db)
	checkGuardError9(t, Apply(t.Context(), db), "23514", "ck_per_policy_adoption")
	requirePER0003SameFingerprint(t, before, guardFingerprint9(t, db))
}
