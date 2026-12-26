// 冻结后的分企业试算只输出水位、摘要和差异类别。
package migrations

import (
	"database/sql"
	"maps"
	"testing"
)

// TestPER0008Reconcile 旧月回执没有逐日依据，不能借其他企业或月份推断。
func TestPER0008Reconcile(t *testing.T) {
	db := perTimeline(t)
	mustExec(t, db, perHandoffRow+perPayrollHandoff)
	checkOK(t, execPER0004(t, db, `UPDATE hcm_per_handoff SET state=$1,receipt_ref=$2,version=2 WHERE id=$3`, "CONFIRMED", "ACK", 1))
	c, _ := conversion8(t, db, PERPiece{})
	before := captureTrial8(t, db)
	trial, err := ReconcilePER(t.Context(), db, 1, c.Fence)
	checkOK(t, err)
	// 两段现行主职都缺岗位与编制，月件无逐日覆盖凭证。
	if trial.Tenant != 1 || trial.Digest == "" || trial.Gaps["LEGACY_RECEIPT"] != 1 || trial.Gaps["POST"] != 2 || trial.Gaps["CAPACITY"] != 2 {
		t.Fatal("历史证据差异未列齐")
	}
	requireTrialRepeat8(t, db, c.Fence, trial)
	requireTrialScope8(t, db, c.Fence)
	if len(PERDrift(before, captureTrial8(t, db))) != 0 {
		t.Fatal("只读试算改变原账")
	}
}

// requireTrialRepeat8 比对同一账面的每个差异计数。
func requireTrialRepeat8(t *testing.T, db *sql.DB, f PERFence, trial PERTrial) {
	t.Helper()
	repeat, err := ReconcilePER(t.Context(), db, 1, f)
	checkOK(t, err)
	if trial.Digest != repeat.Digest || !maps.Equal(trial.Gaps, repeat.Gaps) {
		t.Fatal("同一事实重入改变结果")
	}
}

// requireTrialScope8 另一个企业与没有冻结的窗口不得沿用本企业结果。
func requireTrialScope8(t *testing.T, db *sql.DB, f PERFence) {
	t.Helper()
	trial, err := ReconcilePER(t.Context(), db, 2, f)
	checkOK(t, err)
	if trial.Tenant != 2 || len(trial.Gaps) != 0 {
		t.Fatal("空账混入其他企业数据")
	}
	if _, err = ReconcilePER(t.Context(), db, 99, f); err == nil {
		t.Fatal("未知企业获准")
	}
	// 冻结条件失效后，已查过的企业同样拒绝。
	f.Frozen = false
	if _, err = ReconcilePER(t.Context(), db, 1, f); err == nil {
		t.Fatal("未冻结仍试算")
	}
}
