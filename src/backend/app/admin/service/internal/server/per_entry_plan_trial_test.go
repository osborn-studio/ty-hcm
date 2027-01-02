// 改期可以一起改试用期结束日。批准后各处都要用新日期，没有改的沿用原批准日。
package server_test

import (
	"fmt"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

// TestPEREntryPlanTrial 待审时仍是原日期，批准后查验和本人页一致。
func TestPEREntryPlanTrial(t *testing.T) {
	for name, shift := range map[string]int{"changed": 7, "kept": 0} {
		t.Run(name, func(t *testing.T) {
			f := newPlanTrialFlow(t, 1, 30)
			start, trial := f.doc.EffectiveOn.AddDate(0, 0, -1).Format(time.DateOnly), f.doc.EffectiveOn.AddDate(0, 0, 30)
			child := f.submitTrial(t, start, trial.AddDate(0, 0, shift), shift != 0)
			// 未获批准不能提前改。
			f.checkSelfTrial(t, trial.Format(time.DateOnly))
			approvalConfirm(t, f.checker, approvalAction(dateDeskItem41(t, f.formal0037, child), "APPROVE"))
			want := trial.AddDate(0, 0, shift).Format(time.DateOnly)
			f.checkSelfTrial(t, want)
			// 到岗查验的入职日和试用期结束日都取已落实的。
			q := object{"caseId": fmt.Sprint(f.doc.CaseID), "purpose": "ARRIVAL"}
			plan := f.reader.call(t, verifyPath+"read", q, 200)["arrangement"].(object)
			require.Equal(t, start, plan["date"])
			require.Equal(t, want, plan["probationEnd"])
		})
	}
}

// submitTrial 提前一天入职，只有要改时才带试用期结束日。
func (f *planDateFlow) submitTrial(t *testing.T, day string, trial time.Time, change bool) object {
	t.Helper()
	q := object{"caseId": fmt.Sprint(f.doc.CaseID), "revisionId": fmt.Sprint(f.doc.RevisionID), "day": day,
		"reason": "员工提前到店", "requestId": "plan-trial"}
	if change {
		q["probationEnd"] = trial.Format(time.DateOnly)
	}
	return f.reader.call(t, datePath41+"submit", q, 200)
}

// checkSelfTrial 员工本人看到的试用期结束日。
func (f *planDateFlow) checkSelfTrial(t *testing.T, want string) {
	t.Helper()
	offer := f.intake.selfRead0037(t, f.self)["offer"].(object)
	require.Equal(t, want, offer["probationEnd"])
}
