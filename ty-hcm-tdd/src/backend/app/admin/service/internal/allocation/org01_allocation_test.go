// 同一账套的组织归属先于申请结束时，预览逐项采用更早截止。
package allocation

import (
	"strings"
	"testing"
	"time"
)

// TestORG01AllocationMove 保持原分配截止，拟授对象仅覆盖当前组织归属。
func TestORG01AllocationMove(t *testing.T) {
	f := prepareEditor(t)
	tx := f.target()
	change := f.pendingMove(tx)
	rows := f.inputs()[1:]
	rows[0].Until = moment(change.Add(time.Hour))
	// 授予从改隶前一秒起，仍有可用交集。
	impacts, _, err := ApplyEditor(f.ctx, tx, f.q, rows)
	if err != nil {
		t.Fatal(err)
	}
	if len(impacts) != 1 || len(impacts[0].After) != 1 || !strings.Contains(impacts[0].After[0], moment(change)+"（不含）") {
		t.Fatal("组织改隶未逐项收紧并回显")
	}
}
