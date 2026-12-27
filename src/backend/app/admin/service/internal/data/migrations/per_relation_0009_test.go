// 受保护升级支持四类关系，同轴排他及兼容期原文不得变化。
package migrations

import (
	"database/sql"
	"testing"
)

// TestPER0009Relation 新装和同库重装都须保留完整关系、状态和工资依据。
func TestPER0009Relation(t *testing.T) {
	db := seatBoundaryDB9(t)
	writeRelations9(t, db)
	rejectRelations9(t, db)
	checkOK(t, applyPERGuard(t.Context(), db))
	checkOK(t, Apply(t.Context(), db))
	requireStoredBodies9(t, db, PERGuardFingerprint())
	rejectRelations9(t, db)
}

// writeRelations9 连续半开日期允许换类型，并与另外三个轴同时成立。
func writeRelations9(t *testing.T, db *sql.DB) {
	t.Helper()
	mustExec(t, db, perInsertTerm+`
 (71,1,1,1,31,'RELATION','FULL_TIME','R','2028-02-01','2028-02-02'),
 (72,1,1,1,31,'RELATION','PART_TIME','R','2028-02-02','2028-02-03'),
 (73,1,1,1,31,'RELATION','INTERN','R','2028-02-03','2028-02-04'),
 (74,1,1,1,31,'RELATION','LABOR','R','2028-02-04','2028-02-05'),
 (75,1,1,1,31,'STATUS','REGULAR','R','2028-02-01','2028-02-05'),
 (76,1,1,1,31,'GRADE','G','R','2028-02-01','2028-02-05'),
 (77,1,1,1,31,'PAY_BASIS','72','R','2028-02-01','2028-02-05')`)
}

// rejectRelations9 不能扩大旧轴枚举或沿用未经映射的旧类型写新关系。
func rejectRelations9(t *testing.T, db *sql.DB) {
	t.Helper()
	const row = perInsertTerm + "(80,1,1,1,31,"
	for _, v := range []string{
		"'RELATION','OLD_CONTRACT','R'", "'RELATION','FULL_TIME','  '", "'STATUS','INTERN','R'",
		"'UNKNOWN','LABOR','R'", "'GRADE',' ','R'", "'PAY_BASIS','X',''",
	} {
		expectState(t, db, row+v+",'2028-02-06','2028-02-07')", "23514")
	}
	// 倒置、零长和相交分别验证。
	const valid = row + "'RELATION','FULL_TIME','R',"
	expectState(t, db, valid+"'2028-02-07','2028-02-06')", "23514")
	expectState(t, db, valid+"'2028-02-06','2028-02-06')", "23514")
	expectState(t, db, valid+"'2028-02-02','2028-02-04')", "23P01")
}

// TestPER0009RelationUpgrade 上代保护只在雇佣保存历史类型，不按存量取值动态扩展新写入权限。
func TestPER0009RelationUpgrade(t *testing.T) {
	db := priorProtection(t)
	mustExec(t, db, perInstallSQL(incrementGuardDDL+"\n"+releaseGuardDDL))
	requirePER0003SameFingerprint(t, perSeatReleaseFingerprint, guardFingerprint9(t, db))
	mustExec(t, db, "BEGIN;"+perInsertEmployment+`(31,1,1,1,'E1',11,'C1','OLD_CONTRACT','R1',1,'2028-02-01','2028-03-01');`+
		perInsertSegment+`(41,1,1,1,'S1',31,'PRIMARY',11,'W11','Asia/Shanghai','P11','A','1','Q1','O1','G1','C1','CNY','R1','2028-02-01','2028-03-01'); COMMIT`)
	checkOK(t, applyPERGuard(t.Context(), db))
	requirePER0003SameFingerprint(t, PERGuardFingerprint(), guardFingerprint9(t, db))
	// 原始雇佣不回填，只有已核准的关系可另起属性轴。
	var old string
	checkOK(t, db.QueryRowContext(t.Context(), "SELECT relation_kind FROM hcm_per_employment WHERE id=31").Scan(&old))
	if old != "OLD_CONTRACT" {
		t.Fatal("旧雇佣关系被改写")
	}
	writeRelations9(t, db)
	rejectRelations9(t, db)
}
