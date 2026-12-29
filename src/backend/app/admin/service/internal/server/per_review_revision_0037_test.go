// 入职退撤后仅延续未改变的人工核验，审批仍由新修订独立进行。
package server_test

import (
	"fmt"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

// reviewedPage37 用原单号重读，不能指定旧修订或用审批视图代替核验页。
func (v *intake0035) reviewedPage37(t *testing.T) object {
	t.Helper()
	return v.reader.call(t, verifyPath+"read", object{"caseId": fmt.Sprint(v.d.CaseID), "purpose": "VERIFY"}, 200)
}

// sameReviews37 逐项核对原经办的签署事实，不允许重新生成核验时间。
func sameReviews37(t *testing.T, before, after object, changed string) {
	t.Helper()
	require.Len(t, before["items"], 10)
	require.Len(t, after["items"], 10)
	for _, value := range before["items"].([]any) {
		old := value.(object)
		key := old["item"].(string)
		row := readingItem36(t, after, key)
		require.Equal(t, "PASSED", old["state"], key)
		if key == changed {
			require.Equal(t, "PENDING", row["state"], key)
			require.Empty(t, row["decidedAt"])
			continue
		}
		// 退回审批人和撤回人均不能替代原核验人。
		for _, field := range []string{"state", "generation", "manual", "reviewer", "decidedAt"} {
			require.NotEmpty(t, old[field], "%s %s", key, field)
			require.Equal(t, old[field], row[field], "%s %s", key, field)
		}
	}
}

// TestPER0037BlockedReviews 审批人暂时失去原件查看资格，撤回仍按原核验事实回读。
func TestPER0037BlockedReviews(t *testing.T) {
	x := startFormal0037(t)
	v := x.fillFormal0037(t, formalApplicant0037{})
	before := v.reviewedPage37(t)
	agent := x.approvalAgent(t, "recover", "exception_return")
	sent := approvalConfirm(t, v.reader, approvalAction(v.draft, "SUBMIT"))
	originalUse0015(t, false)
	blocked := approvalConfirm(t, agent, approvalAction(sent, "SUSPEND"))
	next := approvalConfirm(t, v.reader, approvalAction(blocked, "WITHDRAW"))
	v.refresh0037(t)
	require.Equal(t, "VERIFY", v.d.Stage)
	sameReviews37(t, before, v.reviewedPage37(t), "")
	// 恢复审批资格后重新预览并送审。
	originalUse0015(t, true)
	approvalConfirm(t, v.reader, approvalAction(next, "SUBMIT"))
}

// TestPER0037RevisedDate 撤回后调整入职日，员工重新确认后仍需经办人核实证件有效期。
func TestPER0037RevisedDate(t *testing.T) {
	x := startFormal0037(t)
	v, self := reviewedSelf37(t, x)
	before := v.reviewedPage37(t)
	reviseIssued37(t, x, v, "WITHDRAW")
	q := arrangeRequest2(t, x, v)
	day, err := time.Parse(time.DateOnly, x.day)
	require.NoError(t, err)
	q["terms"].(object)["start"] = day.AddDate(0, 0, 1).Format(time.DateOnly)
	got := x.reader.call(t, arrangePath2, q, 200)
	require.Equal(t, "SUPPLEMENT", got["stage"])
	// 已确认安排不能代替人工有效期核验。
	checkReconfirm2(t, x, v, self)
	page := v.reviewedPage37(t)
	sameReviews37(t, before, page, "identity.expiry")
	require.NotContains(t, page["actions"], "SUBMIT")
}
