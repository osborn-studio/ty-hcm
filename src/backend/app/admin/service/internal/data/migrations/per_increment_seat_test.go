// 只在冻结目录完整、排他有效的保护库上复用原席位约束。
package migrations

import (
	"database/sql"
	"errors"
	"strings"
	"testing"
)

// seatExclusions 记录约束本体和支撑索引身份，不能只比较重装后的文本。
func seatExclusions(t *testing.T, db *sql.DB) string {
	t.Helper()
	const query = `SELECT count(*),string_agg(oid::text||'/'||conindid::text,',' ORDER BY conname)
 FROM pg_constraint WHERE conrelid='hcm_per_seat'::regclass AND contype='x' AND convalidated
 AND conname IN ('ex_per_seat_unit','ex_per_seat_segment')`
	var count int
	var ids string
	checkOK(t, db.QueryRowContext(t.Context(), query).Scan(&count, &ids))
	if count != 2 {
		t.Fatalf("席位有效排他数为 %d", count)
	}
	return ids
}

// TestPERIncrementSeatReuse 检查受控启动与普通重装均不重复建索引。
func TestPERIncrementSeatReuse(t *testing.T) {
	db := orgDB(t)
	checkOK(t, applyPERGuard(t.Context(), db))
	original := seatExclusions(t, db)
	checkOK(t, PreparePER(t.Context(), db, signGuard9(t, db), func() error { return errPERGate }))
	if original != seatExclusions(t, db) {
		t.Error("受控重启重建了完整排他")
	}
	checkOK(t, Apply(t.Context(), db))
	if original != seatExclusions(t, db) {
		t.Error("普通重装重建了完整排他")
	}
}

// TestPERIncrementSeatValidation 排他不允许 NOT VALID，直接在真实目录行副本上翻转校验位。
func TestPERIncrementSeatValidation(t *testing.T) {
	db := orgDB(t)
	checkOK(t, applyPERGuard(t.Context(), db))
	tx := seatTx9(t, db)
	rows, err := readPERCatalog(t.Context(), tx)
	checkOK(t, err)
	checkOK(t, tx.Rollback())
	// 验证其余每一个字节都相同时，单个排他校验位仍会挡住重启。
	const prefix = "constraint|ex_per_seat_unit|x|"
	for i, row := range rows {
		if strings.HasPrefix(row, prefix+"true|") {
			rows[i] = strings.Replace(row, prefix+"true|", prefix+"false|", 1)
		}
	}
	if perStage(len(rows), fingerprintPERCatalog(rows)) != "PARTIAL" {
		t.Fatal("接受未校验席位排他")
	}
}

// rejectIncrementDrift 必须原地隔离，不能把未核准的目录自动改回。
func rejectIncrementDrift(t *testing.T, db *sql.DB, damage string) {
	t.Helper()
	permit := signGuard9(t, db)
	mustExec(t, db, damage)
	before := requirePER0003Inventory(t, db, "PARTIAL")
	if !errors.Is(PreparePER(t.Context(), db, permit, func() error { return errPERGate }), errPERGate) {
		t.Fatal("受控入口放行异常目录")
	}
	if !errors.Is(Apply(t.Context(), db), errPERGate) {
		t.Fatal("重装覆盖未知定义")
	}
	requirePER0003SameFingerprint(t, before.Fingerprint, requirePER0003Inventory(t, db, "PARTIAL").Fingerprint)
}

// TestPERIncrementSeatDrift 同名异义、缺失与停用保护的恢复库均须拒绝。
func TestPERIncrementSeatDrift(t *testing.T) {
	const drop = `ALTER TABLE hcm_per_seat DROP CONSTRAINT ex_per_seat_segment`
	const changed = drop + `; ALTER TABLE hcm_per_seat ADD CONSTRAINT ex_per_seat_segment
 EXCLUDE USING gist (tenant_id WITH =,segment_no WITH =) WHERE (state='USED')`
	for label, damage := range map[string]string{"缺失": drop, "改谓词": changed, "停用触发器": `ALTER TABLE hcm_per_seat DISABLE TRIGGER ALL`} {
		t.Run(label, func(t *testing.T) {
			db := orgDB(t)
			checkOK(t, applyPERGuard(t.Context(), db))
			rejectIncrementDrift(t, db, damage)
		})
	}
}
