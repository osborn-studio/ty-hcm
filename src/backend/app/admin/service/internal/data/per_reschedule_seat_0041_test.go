// 改期编制只读试算复用正式占位规则，不产生预留。
package data

import (
	"testing"

	"github.com/stretchr/testify/require"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/orgfacts"
)

// TestPER0041SeatAvailability 锁内逐日报告缺口，免占直接通过且两侧均不写库。
func TestPER0041SeatAvailability(t *testing.T) {
	c := staffDatabase(t)
	db := followupFixtureConn(t, c)
	seedFollowup(t, db, followupParents)
	seedFollowup(t, db, seatSources)
	seedFollowup(t, db, seatApprovals)
	c.HcmPerCapacity.Update().SetLimitCount(0).ExecX(t.Context())
	q := newSeatOrder(3)
	q.Number = nil
	q.Jobs[0].Need.Period = orgfacts.Period{From: "2028-02-27", Until: "2028-03-02"}
	missing, complete, err := availability41(t, c, q)
	require.NoError(t, err)
	require.True(t, complete)
	require.Equal(t, []string{"2028-02-27", "2028-02-28", "2028-02-29", "2028-03-01"}, missing)
	// 免占仍走同一岗位核对，但不因零额度产生缺额日。
	q.Jobs[0].Need.Exempt, q.Jobs[0].Need.Labor, q.Jobs[0].Need.Reason = true, true, "approved"
	missing, complete, err = availability41(t, c, q)
	require.NoError(t, err)
	require.True(t, complete)
	require.Empty(t, missing)
	require.Equal(t, 0, c.HcmPerSeat.Query().CountX(t.Context()))
}

// TestPER0041SeatMissingVersions 名册未覆盖的日期必须逐日列出，而不是空等待。
func TestPER0041SeatMissingVersions(t *testing.T) {
	c := staffDatabase(t)
	db := followupFixtureConn(t, c)
	seedFollowup(t, db, followupParents)
	seedFollowup(t, db, seatSources)
	seedFollowup(t, db, seatApprovals)
	q := newSeatOrder(3)
	q.Number = nil
	q.Jobs[0].Need.Period = orgfacts.Period{From: "2027-12-31", Until: "2028-01-02"}
	missing, complete, err := availability41(t, c, q)
	require.NoError(t, err)
	require.True(t, complete)
	require.Equal(t, []string{"2027-12-31", "2028-01-01"}, missing)
}

// availability41 在同一事务内读取，不断言任何预留写入。
func availability41(t *testing.T, c *ent.Client, q SeatOrder) ([]string, bool, error) {
	t.Helper()
	var missing []string
	var complete bool
	err := staffTransaction(t.Context(), c, func(tx *ent.Tx) error {
		var err error
		missing, complete, err = q.Availability(t.Context(), tx)
		return err
	})
	return missing, complete, err
}
