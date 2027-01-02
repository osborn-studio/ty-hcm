// 两种检出方式、历史恢复与启动都须命中同一组核准指纹。
package migrations

import (
	"database/sql"
	"errors"
	"strings"
	"testing"
)

// TestPER0009LineEndings 串行模拟构建嵌入的两套 SQL，结束时还原初始输入。
func TestPER0009LineEndings(t *testing.T) {
	for name, end := range map[string]string{"LF": "\n", "CRLF": "\r\n"} {
		t.Run(name, func(t *testing.T) {
			checkoutSQL9(t, end)
			db := orgDB(t)
			requireStoredBodies9(t, db, per0007TrustedFingerprint)
			// 兼容库由旧备份恢复过的函数也应可只读识别并切换。
			mustExec(t, db, personDDL)
			requirePER0003SameFingerprint(t, per0007TrustedFingerprint, requirePER0003Inventory(t, db, "0010").Fingerprint)
			repeatGuard9(t, db)
			requireStoredBodies9(t, db, PERGuardFingerprint())
			// 恢复完整政策定义，增量中覆盖的同名计数器函数也须按原顺序恢复。
			mustExec(t, db, policyGuardDDL+"\n"+incrementGuardDDL)
			requirePER0003SameFingerprint(t, PERGuardFingerprint(), guardFingerprint9(t, db))
			checkOK(t, Apply(t.Context(), db))
			requireStoredBodies9(t, db, PERGuardFingerprint())
		})
	}
}

// checkoutSQL9 修改测试进程内的嵌入副本，包含历史和保护阶段的全部多行定义。
func checkoutSQL9(t *testing.T, end string) {
	t.Helper()
	for _, ddl := range []*string{&personDDL, &employmentDDL, &effectDDL, &batchDDL, &docketGuardDDL,
		&materialGuardDDL, &periodGuardDDL, &actionGuardDDL, &policyGuardDDL, &seatGuardDDL, &integrityGuardDDL, &incrementGuardDDL, &releaseGuardDDL, &relationGuardDDL, &monthGuardDDL, &recutGuardDDL, &relationReturnDDL, &cardOwnerDDL, &agentTokenDDL} {
		original := *ddl
		t.Cleanup(func() { *ddl = original })
		*ddl = strings.ReplaceAll(strings.ReplaceAll(original, "\r\n", "\n"), "\n", end)
	}
}

// requireStoredBodies9 同时核对原始正文和指纹，防止只在计算摘要时兼容。
func requireStoredBodies9(t *testing.T, db *sql.DB, want string) {
	t.Helper()
	const query = `SELECT count(*)>=27 AND bool_and(strpos(replace(prosrc,E'\r\n',''),E'\n')=0)
 FROM pg_proc WHERE pronamespace=current_schema()::regnamespace AND prosrc LIKE E'%\n%'`
	var ok bool
	checkOK(t, db.QueryRowContext(t.Context(), query).Scan(&ok))
	if !ok {
		t.Fatal("安装后存在未按 CRLF 保存的多行函数")
	}
	got, err := InspectPER(t.Context(), db)
	checkOK(t, err)
	requirePER0003SameFingerprint(t, want, got.Fingerprint)
}

// TestPER0009BodyDrift 同名同参数、仅更改函数逻辑时也须保持隔离且不自动覆盖。
func TestPER0009BodyDrift(t *testing.T) {
	db := orgDB(t)
	checkOK(t, applyPERGuard(t.Context(), db))
	// 保留原参数、稳定性和语言，仅改变返回值。
	mustExec(t, db, `CREATE OR REPLACE FUNCTION per_policy_adopted(p hcm_per_policy)
 RETURNS boolean LANGUAGE sql STABLE AS $guard$
 SELECT false
$guard$;`)
	before := requirePER0003Inventory(t, db, "PARTIAL")
	if err := Apply(t.Context(), db); !errors.Is(err, errPERGate) {
		t.Fatal("正文已变仍允许重装")
	}
	requirePER0003SameFingerprint(t, before.Fingerprint, requirePER0003Inventory(t, db, "PARTIAL").Fingerprint)
}

// TestPER0009BodyLiteral 函数内的模式同名文本属于业务字面量，不能当成反解前缀去掉。
func TestPER0009BodyLiteral(t *testing.T) {
	db := orgDB(t)
	requirePER0003Inventory(t, db, "0010")
	// 只改异常正文，保留已存储的行尾与其余结构。
	mustExec(t, db, `DO $test$
 DECLARE def text:=pg_get_functiondef('check_per_permanent()'::regprocedure);
 BEGIN
  EXECUTE replace(def,'永久人员标识',current_schema()||'.永久人员标识');
 END $test$`)
	requirePER0003Inventory(t, db, "PARTIAL")
}
