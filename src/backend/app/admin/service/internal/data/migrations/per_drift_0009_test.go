// 目录标识损坏不能让重启降级为原增量安装。
package migrations

import (
	"errors"
	"testing"
)

// TestPER0009Drift 移除标识触发器，原脚本不得重写其余函数或使历史保护失效。
func TestPER0009Drift(t *testing.T) {
	db := orgDB(t)
	checkOK(t, applyPERGuard(t.Context(), db))
	mustExec(t, db, "DROP TRIGGER per_pool_revision ON hcm_task")
	before := requirePER0003Inventory(t, db, "PARTIAL")
	oid := seatIndex6(t, db)
	if err := Apply(t.Context(), db); !errors.Is(err, errPERGate) {
		t.Errorf("损坏目录仍进入旧安装流程，结果 %v", err)
	}
	// 拒绝时不能先修补或改写任何旧对象。
	after := requirePER0003Inventory(t, db, "PARTIAL")
	if before.Fingerprint != after.Fingerprint || seatIndex6(t, db) != oid {
		t.Error("拒绝前发生目录写入")
	}
}
