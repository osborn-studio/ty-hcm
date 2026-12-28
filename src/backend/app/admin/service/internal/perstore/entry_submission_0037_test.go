// 送审及审批复核同一份入职资料计划。
package perstore

import (
	"github.com/stretchr/testify/require"
	"testing"
)

// TestPER0037SubmissionGate 完整安排、核实异议和有效资料版本缺一不可。
func TestPER0037SubmissionGate(t *testing.T) {
	v := EntrySubmission{Mode: "PROXY", Stage: "VERIFY", Arrangements: true}
	v.Plan = EntryProfile{Stage: v.Stage}.Reconcile()
	require.True(t, v.Ready())
	for _, edit := range []func(*EntrySubmission){
		func(s *EntrySubmission) { s.Arrangements = false }, func(s *EntrySubmission) { s.ArrivalIssue = true },
		func(s *EntrySubmission) { s.Mode = "" }, func(s *EntrySubmission) { s.Plan = EntryProfile{Stage: s.Stage, WasShared: true}.Reconcile() },
		func(s *EntrySubmission) { s.Plan = EntryProfile{Stage: s.Stage, CardPending: true}.Reconcile() },
		func(s *EntrySubmission) { s.Plan = EntryProfile{Stage: s.Stage, Missing: IDPhoto}.Reconcile() },
	} {
		x := v
		edit(&x)
		require.False(t, x.Ready())
	}
}
