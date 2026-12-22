// 审批适配器不得接管普通草稿动作。
package per

import (
	"go-wind-admin/app/admin/service/internal/flow"
	"testing"
)

// TestPERApprovalRejectDraft 不允许暂存或作废通过审批入口办理。
func TestPERApprovalRejectDraft(t *testing.T) {
	r := approvalDraft()
	for _, key := range []string{"SAVE", "VOID"} {
		out, err := MoveApproval(r, approvalDecision(r, key, r.Owner), false)
		if err != flow.ErrInvalid || out != (ApprovalMove{}) {
			t.Fatal("草稿动作进入审批", key)
		}
	}
}
