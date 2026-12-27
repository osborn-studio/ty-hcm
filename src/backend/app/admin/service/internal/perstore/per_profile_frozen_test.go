// 无影响的在审单保留当前步骤，不能因只读检查退回。
package perstore

import (
	"github.com/stretchr/testify/require"
	"testing"
)

// TestPER0025Frozen 相同工作和原值不打断审批，资料实际变化才封闭。
func TestPER0025Frozen(t *testing.T) {
	k := EntryProfile{Stage: "APPROVING", WasShared: true, Shared: true}
	require.Equal(t, "APPROVING", k.Reconcile().Stage)
	k.Stage = "APPROVED"
	require.Equal(t, "APPROVED", k.Reconcile().Stage)
	k.Changed = PhoneValue
	require.Equal(t, "BLOCKED", k.Reconcile().Stage)
}
