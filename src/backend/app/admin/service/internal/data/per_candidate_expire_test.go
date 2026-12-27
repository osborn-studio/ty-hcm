// 升组代后保留旧意见和证据，但旧核实不能为新组放行。
package data

import (
	"github.com/stretchr/testify/require"
	"testing"
)

// TestPER0028Expire 旧组逐项作废，不能靠重复作废错误代次推进。
func TestPER0028Expire(t *testing.T) {
	ctx, c := entryDB(t)
	in := nameCommand(ctx, c)
	require.NoError(t, claimName(ctx, c, in))
	tx, err := c.Tx(ctx)
	require.NoError(t, err)
	// 整组失效后仍能查回原意见。
	expired, err := ExpireNameReviews(ctx, tx, in.Set)
	require.NoError(t, tx.Commit())
	require.NoError(t, err)
	require.Equal(t, []int64{in.Review}, expired)
	old := c.HcmPerReview.Query().OnlyX(ctx)
	require.Equal(t, "INVALID", old.State)
	require.Equal(t, "DIFFERENT", *old.Verdict)
	require.Equal(t, in.Check.Proof, *old.ProofID)
	require.Error(t, claimName(ctx, c, in))
}
