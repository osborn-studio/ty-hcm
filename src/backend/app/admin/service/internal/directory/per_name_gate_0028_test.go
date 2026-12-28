// 审批、到岗复核不认缺少真实核查凭据和授权来源的历史行。
package directory

import (
	"testing"

	"github.com/stretchr/testify/require"
	"go-wind-admin/app/admin/service/internal/data/ent"
)

// TestPER0028MissingNameProof 历史完成态和现行通过态均需完整凭据。
func TestPER0028MissingNameProof(t *testing.T) {
	actor, legacy, now := "checker", "DISTINCT", "DIFFERENT"
	a := &approvalTicket{owners: &caseOwners{}}
	row := &ent.HcmPerReview{CheckActorKey: &actor, State: "COMPLETED", Verdict: &legacy}
	require.Error(t, a.passedNames([]*ent.HcmPerReview{row}))
	row.State, row.Verdict = "PASSED", &now
	require.Error(t, a.passedNames([]*ent.HcmPerReview{row}))
}

// TestPER0028PendingWindow 在审期间的入职登记仍须立即刷新同名。
func TestPER0028PendingWindow(t *testing.T) {
	require.True(t, nameRefreshStage("PENDING", "PENDING"))
	require.False(t, nameRefreshStage("APPROVED", "APPLIED"))
}
