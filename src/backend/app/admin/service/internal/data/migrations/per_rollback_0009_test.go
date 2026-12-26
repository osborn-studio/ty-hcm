// 在兼容结构预埋单一冲突，检验整批人事保护切换被拒后仍可原样核查。
package migrations

import (
	"database/sql"
	"errors"
	"reflect"
	"slices"
	"testing"

	"github.com/lib/pq"
)

// TestPER0009Rollback 每项经 perRevisionDB 单独创建 orgDB 随机模式，互不共用异常事实。
func TestPER0009Rollback(t *testing.T) {
	// 前两组都返回外键错误，须区分跨账借用和目标不存在。
	t.Run("04同企业跨账引用父修订", rollbackDocket9)
	t.Run("05密封资料缺少人员", rollbackSecret9)
	// 后两组在前置保护已安装后才发现冲突。
	t.Run("06有效编制期间重叠", rollbackCapacity9)
	t.Run("07取消已完成但没有复核人", rollbackDecision9)
}

// rollbackDocket9 单据自身及根单仍在第一账套，只有父修订来自同企业第二账套。
func rollbackDocket9(t *testing.T) {
	db := perRevisionDB(t)
	seed0004Memberships(t, db)
	mustExec(t, db, docket0004Insert)
	// 仅改父修订，避免同时触发其他原单外键。
	const update = `UPDATE hcm_per_docket SET parent_revision_id=$1 WHERE case_id=$2`
	checkOK(t, execPER0004(t, db, update, 2, 1))
	checkGuardRollback9(t, db, "23503", "fk_per_docket_parent")
	// 拒绝后仍能沿企业编号找到另一账套的真实父修订。
	const read = `SELECT count(*)=1 FROM hcm_per_docket d JOIN hcm_revision r
 ON r.tenant_id=d.tenant_id AND r.id=d.parent_revision_id
 WHERE d.tenant_id=$1 AND d.case_id=$2 AND d.book_id=$3 AND r.book_id=$4`
	requireRollbackRows9(t, db, read, 1, 1, 1, 2)
}

// rollbackSecret9 只写合成密封引用，不创建对应的人员档案。
func rollbackSecret9(t *testing.T) {
	db := perRevisionDB(t)
	checkOK(t, execPER0004(t, db, per0006SecretWrite, 71, "missing", "sealed", per0007Digest))
	checkGuardRollback9(t, db, "23503", "fk_per_secret_person_id")
	// 既不能删除密封行，也不能为通过外键而补造人员。
	const read = `SELECT count(*)=1 FROM hcm_per_secret s
 WHERE s.tenant_id=$1 AND s.id=$2 AND s.person_id=$3 AND NOT EXISTS
 (SELECT FROM hcm_per_person p WHERE p.tenant_id=s.tenant_id AND p.id=s.person_id)`
	requireRollbackRows9(t, db, read, 1, 71, 11)
}

// rollbackCapacity9 将有效前段延长一天，不改已经替代的历史版本。
func rollbackCapacity9(t *testing.T) {
	db := perRevisionDB(t)
	per0006SeedPolicies(t, db)
	per0006WriteCapacity(t, db)
	// 两段各自有效，只有组合后才违反岗位日期排他。
	const update = `UPDATE hcm_per_capacity SET valid_until=$1 WHERE id=$2`
	checkOK(t, execPER0004(t, db, update, "2028-02-17", 82))
	checkGuardRollback9(t, db, "23P01", "ex_per_capacity_post")
	// 仍须读到重叠日的两个现行切片，不能把其中一个改成历史版。
	const read = `SELECT count(*)=2 FROM hcm_per_capacity WHERE tenant_id=$1 AND quota_key=$2
 AND superseded_by IS NULL AND daterange(valid_from,valid_until,'[)') @> $3::date`
	requireRollbackRows9(t, db, read, 1, "Q1", "2028-02-16")
}

// rollbackDecision9 经办身份、命令和原修订均有效，取消终态唯独缺少复核。
func rollbackDecision9(t *testing.T) {
	db := perRevisionDB(t)
	seed0004Memberships(t, db)
	seedPERAudit(t, db)
	// 执行三列都为空，单独命中复核身份检查。
	const add = `INSERT INTO hcm_per_decision(tenant_id,book_id,revision_id,kind,basis_digest,
 state,member_id,binding_id,actor_key,command_id,decided_at)
 VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11)`
	checkOK(t, execPER0004(t, db, add, 1, 1, 1, "CANCEL", per0007Basis, "COMPLETED", 1, 1, "U1", 1, "2028-02-25T11:00:00+08:00"))
	checkGuardRollback9(t, db, "23514", "ck_decision_roles")
	// 拒绝后不能退回等待状态或填入虚构的复核凭据。
	const read = `SELECT count(*)=1 FROM hcm_per_decision WHERE tenant_id=$1 AND revision_id=$2
 AND kind=$3 AND state=$4 AND decided_at IS NOT NULL AND check_member_id IS NULL
 AND check_binding_id IS NULL AND check_actor_key IS NULL AND check_command_id IS NULL`
	requireRollbackRows9(t, db, read, 1, 1, "CANCEL", "COMPLETED")
}

// checkGuardRollback9 同时核对规范目录、物理对象身份及各企业完整事实摘要。
func checkGuardRollback9(t *testing.T, db *sql.DB, state, constraint string) {
	t.Helper()
	// 只接受仍留三列席位键且未安装试装保护的兼容基线。
	before := requirePER0003Inventory(t, db, "0010")
	requirePER0003SameFingerprint(t, per0007TrustedFingerprint, before.Fingerprint)
	objects, facts := rollbackObjects9(t, db), ledger0004Read(t, db)
	// 即使拒绝原因不符也继续从事务外查验。
	checkGuardError9(t, applyPERGuard(t.Context(), db), state, constraint)
	// 目录按全部字段比较，不允许沿用同阶段的另一个结构。
	after, err := InspectPER(t.Context(), db)
	checkOK(t, err)
	if !reflect.DeepEqual(before, after) {
		t.Error("切换被拒后目录盘点结果改变")
	}
	checkRollbackIntegrity9(t, db, objects, facts)
}

// checkRollbackIntegrity9 同名重建不改变目录摘要，业务行也不计入结构指纹。
func checkRollbackIntegrity9(t *testing.T, db *sql.DB, objects string, facts []PERTenantInventory) {
	t.Helper()
	// 原对象必须继续存在。
	if rollbackObjects9(t, db) != objects {
		t.Error("旧触发器、函数或席位索引被重建")
	}
	// 所有企业的行摘要都要保持一致。
	if !slices.Equal(facts, ledger0004Read(t, db)) {
		t.Error("切换被拒后企业账面发生变化")
	}
}

// checkGuardError9 必须能从原错误链定位预期冲突，不输出数据库原始载荷。
func checkGuardError9(t *testing.T, err error, state, constraint string) {
	t.Helper()
	var pg *pq.Error
	// 拒绝静默成功、语法错误或其他约束引起的假阳性。
	if err == nil {
		t.Errorf("存在冲突仍安装成功，期望 %s 触发 %s", constraint, state)
	} else if !errors.As(err, &pg) {
		t.Errorf("未保留 %s 的数据库错误链", constraint)
	} else if pg.SQLState() != state || pg.Constraint != constraint {
		t.Errorf("期望 %s 触发 %s，实际为 %s 的 %s", constraint, state, pg.Constraint, pg.SQLState())
	}
}

// rollbackObjects9 批量提取旧触发器与对应函数的 OID，并核对席位键的列序和唯一性。
func rollbackObjects9(t *testing.T, db *sql.DB) string {
	t.Helper()
	// 同一模式内按触发器 OID 固定顺序，显式确认旧政策函数仍绑定。
	const read = `SELECT jsonb_build_array(i.indexrelid,jsonb_agg(jsonb_build_array(t.oid,t.tgfoid) ORDER BY t.oid))::text
 FROM pg_trigger t JOIN pg_class c ON c.oid=t.tgrelid CROSS JOIN pg_index i
 WHERE c.relnamespace=current_schema()::regnamespace AND NOT t.tgisinternal
 AND i.indexrelid=$1 AND i.indrelid=$2::regclass AND i.indisunique AND i.indisvalid AND i.indnatts=3
 AND pg_get_indexdef(i.indexrelid,1,true)=$3 AND pg_get_indexdef(i.indexrelid,2,true)=$4
 AND pg_get_indexdef(i.indexrelid,3,true)=$5
 GROUP BY i.indexrelid HAVING bool_or(t.tgname=$6 AND t.tgfoid=$7::regprocedure)`
	// 原三列索引或旧函数缺失时，禁止把空结果当作两次一致。
	var objects string
	checkOK(t, db.QueryRowContext(t.Context(), read, seatIndex6(t, db), "hcm_per_seat", "tenant_id",
		"revision_id", "segment_no", "tr_per_policy_version", "check_per_policy_version()").Scan(&objects))
	return objects
}

// requireRollbackRows9 按原业务条件回查冲突行，避免只有行数相同。
func requireRollbackRows9(t *testing.T, db *sql.DB, query string, args ...any) {
	t.Helper()
	var intact bool
	checkOK(t, db.QueryRowContext(t.Context(), query, args...).Scan(&intact))
	// 各组异常必须留给后续对账，切换事务不能顺手清理。
	if !intact {
		t.Fatal("拒绝安装后原异常事实缺失或被更改")
	}
}
