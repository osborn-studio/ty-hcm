// 政策版本在真实 PostgreSQL 隔离库内验证核准、收口与历史保护。
package migrations

import (
	"database/sql"
	"errors"
	"go-wind-admin/app/admin/service/internal/cleanup"
	"strings"
	"testing"
)

// perPolicy0009 描述一条完全合成的人事政策版本。
type perPolicy0009 struct {
	id    int64  // 企业内合成主键及修订号。
	key   string // 相同业务键用于组成版本链。
	from  string // 左闭生效日。
	state string // 初始核准状态。
}

// perConfirm0009 以双人核准和决定时刻推进待核版本。
const perConfirm0009 = `UPDATE hcm_per_policy SET state=$1,checker_binding_id=$2,decision_at=$3,version=version+1
 WHERE tenant_id=$4 AND id=$5 AND state=$6`

// perVoid0009 只允许未采用版本按核准事件作废。
const perVoid0009 = `UPDATE hcm_per_policy SET state=$1,voided_at=$2,version=version+1 WHERE tenant_id=$3 AND id=$4`

// TestPER0009Policy 验证完整正反链及重复安装保持原有保护。
func TestPER0009Policy(t *testing.T) {
	db := orgDB(t)
	preparePER0009(t, db)
	insertPER0009(t, db, perPolicy0009{id: 5, key: "legacy", from: "2028-01-01", state: "LEGACY"})
	checkOK(t, applyPERGuard(t.Context(), db))
	checkPER0009Successor(t, db)
	checkPER0009Replacement(t, db)
	expectPER0009(t, db, perConfirm0009, "23514", "CONFIRMED", 2, "2028-01-02", 1, 5, "LEGACY")
	checkOK(t, applyPERGuard(t.Context(), db))
	verifyPER0009(t, db)
}

// preparePER0009 准备企业、账套及两名不同的合成经办绑定。
func preparePER0009(t *testing.T, db *sql.DB) {
	t.Helper()
	checkOK(t, execPER0004(t, db, `INSERT INTO hcm_tenant_guard(tenant_id) VALUES($1)`, 1))
	seedBook(t, db)
}

// insertPER0009 使用绑定值写入内容完整但尚未产生业务引用的政策。
func insertPER0009(t *testing.T, db *sql.DB, p perPolicy0009) {
	t.Helper()
	var maker any
	// LEGACY 保持旧数据缺少双人核准字段的兼容形态。
	if p.state != "LEGACY" {
		maker = 1
	}
	checkOK(t, execPER0004(t, db, `INSERT INTO hcm_per_policy
 (tenant_id,id,kind,policy_key,revision_no,spec,approval_ref,digest,valid_from,state,maker_binding_id)
 VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11)`, 1, p.id, "NUMBER", p.key, p.id,
		`{"prefix":"P","width":6}`, "approval", strings.Repeat("a", 64), p.from, p.state, maker))
}

// checkPER0009Successor 验证冻结内容、采用保护以及先收口后核准。
func checkPER0009Successor(t *testing.T, db *sql.DB) {
	t.Helper()
	insertPER0009(t, db, perPolicy0009{id: 1, key: "permanent", from: "2028-01-01", state: "REQUESTED"})
	expectPER0009(t, db, `UPDATE hcm_per_policy SET spec=$1,version=version+1 WHERE tenant_id=$2 AND id=$3`, "23514", `{"width":7}`, 1, 1)
	expectPER0009(t, db, perConfirm0009, "23514", "CONFIRMED", 1, "2028-01-02", 1, 1, "REQUESTED")
	confirmPER0009(t, db, 1)
	adoptPER0009(t, db, 1)
	expectPER0009(t, db, perVoid0009, "23514", "VOIDED", "2028-02-01", 1, 1)
	insertPER0009(t, db, perPolicy0009{id: 2, key: "permanent", from: "2028-02-01", state: "REQUESTED"})
	expectPER0009(t, db, perConfirm0009, "23514", "CONFIRMED", 2, "2028-02-02", 1, 2, "REQUESTED")
	replacePolicy9(t, db, 2, false)
	expectPER0009(t, db, `UPDATE hcm_per_policy SET digest=$1,version=version+1 WHERE tenant_id=$2 AND id=$3`, "23514", strings.Repeat("b", 64), 1, 2)
}

// checkPER0009Replacement 验证同日起仅未采用版本可作废并换版。
func checkPER0009Replacement(t *testing.T, db *sql.DB) {
	t.Helper()
	insertPER0009(t, db, perPolicy0009{id: 3, key: "replace", from: "2028-03-01", state: "REQUESTED"})
	confirmPER0009(t, db, 3)
	insertPER0009(t, db, perPolicy0009{id: 4, key: "replace", from: "2028-03-01", state: "REQUESTED"})
	replacePolicy9(t, db, 4, true)
}

// confirmPER0009 以独立复核人完成一次合法核准。
func confirmPER0009(t *testing.T, db *sql.DB, id int64) {
	t.Helper()
	checkOK(t, execPER0004(t, db, perConfirm0009, "CONFIRMED", 2, "2028-01-02", 1, id, "REQUESTED"))
}

// replacePolicy9 在同一事务先收口或作废，再以独立身份核准后继。
func replacePolicy9(t *testing.T, db *sql.DB, id int64, sameDay bool) {
	t.Helper()
	tx, err := db.BeginTx(t.Context(), nil)
	checkOK(t, err)
	defer cleanup.Finish(tx.Rollback)
	if sameDay {
		_, err = tx.ExecContext(t.Context(), perVoid0009, "VOIDED", "2028-03-02", 1, id-1)
	} else {
		_, err = tx.ExecContext(t.Context(), closePolicy9, "2028-02-01", id, 1, id-1)
	}
	checkOK(t, err)
	// 最终连续性由提交时的延迟检查保证。
	_, err = tx.ExecContext(t.Context(), perConfirm0009, "CONFIRMED", 2, "2028-01-02", 1, id, "REQUESTED")
	checkOK(t, err)
	checkOK(t, tx.Commit())
}

// adoptPER0009 用计数器引用表示政策已经实际采用。
func adoptPER0009(t *testing.T, db *sql.DB, id int64) {
	t.Helper()
	checkOK(t, execPER0004(t, db, `INSERT INTO hcm_per_counter
 (tenant_id,id,series_key,next_value,policy_id) VALUES($1,$2,$3,$4,$5)`, 1, id, "permanent", 1, id))
}

// expectPER0009 仅接受预期业务约束错误，避免语法错误被误判。
func expectPER0009(t *testing.T, db *sql.DB, query, want string, args ...any) {
	t.Helper()
	_, err := db.ExecContext(t.Context(), query, args...)
	var code interface{ SQLState() string }
	if !errors.As(err, &code) || code.SQLState() != want {
		t.Fatalf("期望 SQLSTATE %s，得到 %v", want, err)
	}
}

// verifyPER0009 回读收口结果并核实同名触发器监听全部更新列。
func verifyPER0009(t *testing.T, db *sql.DB) {
	t.Helper()
	var until string
	var closedBy int64
	checkOK(t, db.QueryRowContext(t.Context(), `SELECT valid_until::text,closed_by FROM hcm_per_policy
 WHERE tenant_id=$1 AND id=$2`, 1, 1).Scan(&until, &closedBy))
	if until != "2028-02-01" || closedBy != 2 {
		t.Fatalf("收口结果不符：%s -> %d", until, closedBy)
	}
	// 旧监听列清单必须已经被全行监听替换。
	var columns string
	checkOK(t, db.QueryRowContext(t.Context(), `SELECT tgattr::text FROM pg_trigger
 WHERE tgrelid='hcm_per_policy'::regclass AND tgname='tr_per_policy_version' AND NOT tgisinternal`).Scan(&columns))
	if columns != "" {
		t.Fatalf("触发器仍只监听部分列：%s", columns)
	}
}
