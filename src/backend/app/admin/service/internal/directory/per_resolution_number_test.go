// 仅核对已有工作号主的选择，发号由工号流程负责。
package directory

import (
	"github.com/stretchr/testify/require"
	"testing"
)

// TestPER0029Owners 按在职、最近已核工作选公司主号，旧经历重叠不得擅选。
func TestPER0029Owners(t *testing.T) {
	k := resolutionSample()
	k.To.Jobs[0].Company = "B"
	k.To.Jobs[0].Until = "2025-08-01"
	require.Equal(t, int64(22), k.Review().CompanyOwners["B"])
	k.From.Jobs[0].Active = false
	k.From.Jobs[0].Until = "2026-01-01"
	require.Equal(t, int64(22), k.Review().CompanyOwners["B"])
	k.To.Jobs[0].Until = "2025-12-01"
	require.Equal(t, "VERIFY_NUMBER", k.Review().State)
	k.To.Jobs[0].Until = "2026-01-01"
	require.Equal(t, "VERIFY_NUMBER", k.Review().State)
}

// TestPER0029Draft 送审先核经办，批准不得用旧人，证据未齐的草稿不能放行。
func TestPER0029Draft(t *testing.T) {
	k := resolutionSample()
	k.Step = "DRAFT"
	k.Approver.Actor = ""
	require.Equal(t, "READY", k.Review().State)
	k.Step = "APPROVING"
	require.Equal(t, "TRANSFER", k.Review().State)
	k = absentFiles()
	k.Step = "DRAFT"
	require.Equal(t, "SUPPLEMENT", k.Review().State)
	k.Step = "UNKNOWN"
	require.Equal(t, "BLOCKED", k.Review().State)
}
