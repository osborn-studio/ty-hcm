// 审批、到岗复核不认缺少真实核查凭据和授权来源的历史行。
package directory

import (
	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/perstore"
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

// TestPER0028RefreshDependency 无仓储不得静默通过，缺来源也不能重派。
func TestPER0028RefreshDependency(t *testing.T) {
	a, _ := docketFixture14()
	require.Error(t, a.refreshOtherNames(&ent.HcmPerPerson{ID: 1}, 1))
}

// TestPER0028RefreshOutcome 可信唯一命中仅重留证据，多根冲突停止，普通同名才派任务。
func TestPER0028RefreshOutcome(t *testing.T) {
	strong := perstore.Candidate{ID: 1, Root: 1, Strong: true}
	weak := perstore.Candidate{ID: 2, Root: 2}
	require.Equal(t, "UNIQUE", data.NameOutcome([]perstore.Candidate{strong}))
	require.Equal(t, "CONFLICT", data.NameOutcome([]perstore.Candidate{strong, weak}))
	require.Equal(t, "CANDIDATES", data.NameOutcome([]perstore.Candidate{weak}))
	require.Equal(t, "NONE", data.NameOutcome(nil))
}
