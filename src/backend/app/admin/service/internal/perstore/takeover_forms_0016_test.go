// 接手白名单必须与目录按异动轴分出的真实表单名对应。
package perstore

import (
	"testing"

	"go-wind-admin/app/admin/service/internal/flow"
)

// TestPER0016PendingForms 普通异动、借调、调动和离职在同一待提交阶段适用同一限制。
func TestPER0016PendingForms(t *testing.T) {
	for _, kind := range []string{"term", "secondment", "transfer", "exit"} {
		for _, state := range []string{"DRAFT", "RETURNED", "WITHDRAWN"} {
			t.Run(kind+"/"+state, func(t *testing.T) {
				checkTakeoverAllowed(t, takeoverAllowed{kind: kind, stage: "SUBMIT", mode: "NONE", approval: state, cause: "LEFT", duty: "CONTINUE"})
			})
		}
		t.Run(kind+"/非待提交", func(t *testing.T) { rejectOtherPER0016Stages(t, kind) })
	}
	// 历史登记、纠错和未知表单即使冒用待提交进度也不在名单。
	for _, kind := range []string{"history", "resolution", "unknown"} {
		q := takeoverFixture()
		q.kind, q.stage, q.fillMode = kind, "SUBMIT", "NONE"
		assertTakeover(t, q, takeoverDelta{}, flow.ErrState)
	}
}

// rejectOtherPER0016Stages 退回与撤回必须已经核销，不能承接在审、执行或填写身份。
func rejectOtherPER0016Stages(t *testing.T, kind string) {
	t.Helper()
	q := takeoverFixture()
	q.kind, q.stage, q.fillMode = kind, "SUBMIT", "NONE"
	for _, state := range []string{"RETURNED", "WITHDRAWN", "APPROVED", "PENDING", "VOID", "BLOCKED"} {
		q.approval = state
		assertTakeover(t, q, takeoverDelta{}, flow.ErrState)
	}
	q.approval, q.stage = "DRAFT", "VERIFY"
	assertTakeover(t, q, takeoverDelta{}, flow.ErrState)
	q.stage, q.fillMode = "SUBMIT", "PROXY"
	assertTakeover(t, q, takeoverDelta{}, flow.ErrState)
}
