// 用合成原单试装期间约束，不把新写能力带入旧入口。
package migrations

import (
	"database/sql"
	_ "embed"
	"testing"
)

// periodReferences 仅在本卡的独立测试模式生效。
//
//go:embed per_period_references.sql
var periodReferences string

// periodTrialDB6 在已有资料和审批引用上重复安装。
func periodTrialDB6(t *testing.T) *sql.DB {
	db := materialTrialDB(t)
	seedPERSeries(t, db)
	mustExec(t, db, periodReferences)
	mustExec(t, db, periodReferences)
	return db
}

// TestPER0006PermanentOwner 原号永久跟随首次认领者，禁止先改、先删再发。
func TestPER0006PermanentOwner(t *testing.T) {
	db := periodTrialDB6(t)
	checkOK(t, execPER0004(t, db, per0006OwnerInsert, 301, 1, "first", "proof", 1))
	const change = `UPDATE hcm_per_staff_owner SET subject_key=$1 WHERE id=$2`
	requirePER0004SQLState(t, execPER0004(t, db, change, "other", 301), "23514")
	requirePER0004SQLState(t, execPER0004(t, db, `DELETE FROM hcm_per_staff_owner WHERE id=$1`, 301), "23514")
	requirePER0004SQLState(t, execPER0004(t, db, per0006OwnerInsert, 302, 1, "other", "proof", 1), "23505")
	// 企业外的原修订不能作为初次认领依据。
	requirePER0004SQLState(t, execPER0004(t, db, per0006OwnerInsert, 303, 2, "other", "proof", 1), "23503")
}
