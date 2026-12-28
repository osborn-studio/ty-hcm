// 改期只重查原修订留额，沿用原号时即使新号已尽也无须占额。
package data

import (
	"testing"

	"github.com/stretchr/testify/require"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/perstore"
)

// TestPER0041ReuseNumber 核准旧号的同一人可以改期，不能改成本人以外的主号。
func TestPER0041ReuseNumber(t *testing.T) {
	c, ctx := prepareNumbers(t, 99999), t.Context()
	q, claim := newApplication(1, "ENTRY"), archiveClaim()
	claim.Subject = q.Lookup.Root
	require.NoError(t, tryOwner(ctx, c, claim))
	q.Lookup.Rehire, q.Lookup.CanRead = true, true
	q.Lookup.History = []perstore.StaffWork{{TenantID: 1, Company: "J", Root: q.Lookup.Root, Number: "0007", Period: claim.Period, Confirmed: true}}
	// 复核只调用正式改期共用的原号检查，不给原修订或子单加留号。
	check := func(tx *ent.Tx) error { return q.CheckReservation(ctx, tx) }
	require.NoError(t, staffTransaction(ctx, c, check))
	require.Zero(t, c.HcmPerNumberHold.Query().CountX(ctx))
	q.Lookup.Root, q.Lookup.History[0].Root = "other", "other"
	require.Error(t, staffTransaction(ctx, c, check))
}
