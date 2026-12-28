// 已核实有误的代录异议留下独立重开结果，不得被核实无误覆盖。
package per

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

// TestPER0036ReopenEvidence 重开只改变本次代录结论，仍不允许送审或到岗。
func TestPER0036ReopenEvidence(t *testing.T) {
	p := ProxyRecord{Subject: "employee", Clerk: "clerk", Recorded: time.Now(), Reason: "NO_LOGIN", Response: "DISPUTED", OwnerEpoch: 1, FillEpoch: 1, Edition: 1}
	got, err := p.Decide(ProxyAction{Kind: "REOPEN", Actor: "clerk", Stage: "ARRIVAL", ReasonRef: 7})
	require.NoError(t, err)
	require.Equal(t, "REOPEN", got.Response)
	require.False(t, got.CanSubmit())
	require.False(t, got.Ready())
}
