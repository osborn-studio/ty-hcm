// 正式送审前只认同一修订、逐项指向原异议的失效结论。
package directory

import (
	"testing"

	"github.com/stretchr/testify/require"
	"go-wind-admin/app/admin/service/internal/data/ent"
)

// TestPER0037ArrivalIssue 尚未核实、确有错误、跨版失效及其他事项都不能消除原异议。
func TestPER0037ArrivalIssue(t *testing.T) {
	id := int64(3)
	issue := &ent.HcmPerArrival{ID: id, RevisionID: 9, Kind: "MISMATCH"}
	clear := &ent.HcmPerArrival{PriorID: &id, RevisionID: 8, Kind: "INVALID"}
	rows := []*ent.HcmPerArrival{issue, clear}
	require.True(t, submissionIssue(rows))
	clear.RevisionID, clear.Kind = 9, "VERIFY"
	require.True(t, submissionIssue(rows))
	clear.Kind = "INVALID"
	require.False(t, submissionIssue(rows))
	rows = append(rows, &ent.HcmPerArrival{ID: 5, RevisionID: 9, Kind: "OBJECTION"})
	require.True(t, submissionIssue(rows))
}
