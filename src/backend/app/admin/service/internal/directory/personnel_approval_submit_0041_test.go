// 锁内送审函数继续拒绝已经失效的预览凭据。
package directory

import (
	"errors"
	"testing"

	api "go-wind-admin/api/gen/go/hcm/service/v1"
	"go-wind-admin/app/admin/service/internal/flow"
	"go-wind-admin/app/admin/service/internal/per"
)

// TestPER0041SubmitLockedProof 共用写入口不得绕过原审批的预览摘要。
func TestPER0041SubmitLockedProof(t *testing.T) {
	ticket := &approvalTicket{proof: "current"}
	action := &api.PersonnelApprovalAction{Action: "SUBMIT", Proof: "stale"}
	_, err := ticket.submitLocked(per.ApprovalMove{}, action, flow.Request{})
	if !errors.Is(err, ErrConflict) {
		t.Fatalf("失效预览应返回冲突，实际为 %v", err)
	}
}
