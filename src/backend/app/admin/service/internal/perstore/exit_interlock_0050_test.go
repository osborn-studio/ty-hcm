// 同一工作所有关联事项共用一个在办集合。
package perstore

import (
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/per"
	"testing"
)

// TestPER0050Interlock 各动作分别在办时按对应种类封锁，未知或核验中不能按空闲办理。
func TestPER0050Interlock(t *testing.T) {
	for kind, want := range map[string]per.ExitInterlock{
		"RESCHEDULE_EXIT": {Change: true}, "CANCEL_EXIT": {Change: true}, "EXIT_REPLACE": {Replacement: true},
		"RESTORE_EXIT": {Correction: true}, "CONFIRM_EXIT": {Confirmation: true}, "EXIT_RESUME": {Restore: true}, "EXIT": {Unknown: true},
	} {
		row := &ent.HcmPerDocket{Kind: kind, Stage: "PENDING"}
		if exitBusy([]*ent.HcmPerDocket{row}) != want {
			t.Fatal("未识别在途事项", kind)
		}
		// 即使无其他申请，待核中的原尝试也不能放行。
		row.Stage = "CHECKING"
		want.Unknown = true
		if exitBusy([]*ent.HcmPerDocket{row}) != want {
			t.Fatal("遗漏未知结果", kind)
		}
	}
}
