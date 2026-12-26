// 验证冗余标识丢失和停用内部外键触发器均不能绕开目录检查。
package migrations

import (
	"errors"
	"testing"
)

// TestPER0009PartialRestart 删除常见的切换标识，其他有效保护不应退回旧流程。
func TestPER0009PartialRestart(t *testing.T) {
	db := orgDB(t)
	checkOK(t, applyPERGuard(t.Context(), db))
	mustExec(t, db, `DROP TRIGGER per_pool_revision ON hcm_task;
 DROP TRIGGER tr_per_policy_continuity ON hcm_per_policy;
 DROP FUNCTION per_policy_continuity()`)
	before := requirePER0003Inventory(t, db, "PARTIAL")
	if err := Apply(t.Context(), db); !errors.Is(err, errPERGate) {
		t.Fatal("保护标识残缺仍进入安装")
	}
	if requirePER0003Inventory(t, db, "PARTIAL").Fingerprint != before.Fingerprint {
		t.Fatal("拒绝后已有约束被修改")
	}
}

// disableReference9 只停用当前隔离模式中的外键插入检查，不改变应用触发器。
const disableReference9 = `DO $test$
DECLARE tr text;
BEGIN
 SELECT t.tgname INTO STRICT tr FROM pg_trigger t JOIN pg_constraint k ON t.tgconstraint=k.oid
 WHERE t.tgrelid='hcm_per_secret'::regclass AND k.conname='fk_per_secret_person_id'
 AND t.tgisinternal AND t.tgtype & 4 = 4;
 EXECUTE format('ALTER TABLE hcm_per_secret DISABLE TRIGGER %I',tr);
END $test$`

// TestPER0009InternalTrigger 备份恢复遗漏内部触发器，即使约束定义未变也必须拒绝。
func TestPER0009InternalTrigger(t *testing.T) {
	db := orgDB(t)
	checkOK(t, applyPERGuard(t.Context(), db))
	mustExec(t, db, disableReference9)
	before := requirePER0003Inventory(t, db, "PARTIAL")
	if err := Apply(t.Context(), db); !errors.Is(err, errPERGate) {
		t.Fatal("外键检查已停用仍允许重启")
	}
	if requirePER0003Inventory(t, db, "PARTIAL").Fingerprint != before.Fingerprint {
		t.Fatal("拒绝时改动外键保护")
	}
}
