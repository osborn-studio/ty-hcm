// 平台签发与消费需各自复查原主成员在当下仍有效。
package data

import (
	"github.com/stretchr/testify/require"
	"testing"
)

// TestPER0024Member 已发票后主成员被停用，原票不得再用或重发。
func TestPER0024Member(t *testing.T) {
	ctx, c, a := activationFixture(t)
	ticket := issueForEntry(t, ctx, c, a)
	c.Membership.Update().SetStatus("DISABLED").ExecX(ctx)
	a.Command++
	tx, err := c.Tx(ctx)
	require.NoError(t, err)
	_, err = IssueActivation(ctx, tx, a)
	require.NoError(t, tx.Rollback())
	require.Error(t, err)
	a.Operator = a.User
	require.Error(t, consumeForEntry(ctx, c, a, ticket))
	require.Nil(t, c.UserCredential.Query().OnlyX(ctx).Credential)
}

// TestPER0024Bound 锁内发现待激活账号已有绑定，须先核实，不能再发行。
func TestPER0024Bound(t *testing.T) {
	ctx, c, a := activationFixture(t)
	c.HcmPersonBinding.Create().SetUserID(int64(a.User)).SetPersonKey("previous").SetBoundAt(a.At).SetEvidenceRef("legacy").ExecX(ctx)
	tx, err := c.Tx(ctx)
	require.NoError(t, err)
	_, err = IssueActivation(ctx, tx, a)
	require.NoError(t, tx.Rollback())
	require.Error(t, err)
}
