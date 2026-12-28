// 自然结束的兼岗在离职确认前后均只占用原期间，不重复退额。
package server_test

import (
	"testing"

	"github.com/stretchr/testify/require"
	u "go-wind-admin/app/admin/service/internal/data/ent/hcmperseat"
	s "go-wind-admin/app/admin/service/internal/data/ent/hcmpersegment"
	"go-wind-admin/pkg/entgo/viewer"
)

// TestPER0051EarlierPart 正式派发的兼岗先结束，后办离职及回读均不得再释放其独立单位。
func TestPER0051EarlierPart(t *testing.T) {
	a := additionalExit0050(t, "PART_TIME")
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	part := db.HcmPerSegment.Query().Where(s.Kind("PART_TIME")).OnlyX(ctx)
	old := db.HcmPerSeat.Query().Where(u.SegmentID(part.ID)).OnlyX(ctx)
	require.NotNil(t, part.ValidUntil)
	require.Equal(t, part.ValidUntil, old.ValidUntil)
	a.day = part.ValidUntil.AddDate(0, 0, 1)
	c := a.delegatedIssue50(t)
	draft := a.reader.call(t, issuePath50, c.issueInput50(t), 200)
	c.finishDelegated51(t, draft)
	// 连同原退额依据和版本一起核对，不能以相同止日掩盖重复写入。
	now := db.HcmPerSegment.GetX(ctx, part.ID)
	seat := db.HcmPerSeat.Query().Where(u.SegmentID(part.ID)).OnlyX(ctx)
	require.Equal(t, part.Version, now.Version)
	require.Equal(t, part.ValidUntil, now.ValidUntil)
	require.Equal(t, old.ID, seat.ID)
	require.Equal(t, old.Version, seat.Version)
	require.Equal(t, old.ReleaseRef, seat.ReleaseRef)
	require.Equal(t, old.ValidUntil, seat.ValidUntil)
}

// finishDelegated51 已有委托时由受托人终审，获权经办重放本次确认。
func (c *closing0017) finishDelegated51(t *testing.T, draft object) {
	t.Helper()
	sent := approvalConfirm(t, c.reader, approvalAction(draft, "SUBMIT"))
	ready := approvalConfirm(t, c.officer, approvalAction(sent, "APPROVE"))
	action := entryAction(ready, "CONFIRM_EXIT")
	approvalConfirm(t, c.reader, action)
	c.reader.call(t, approvalPath+"change", action, 200)
	db, ctx := c.db.Client, viewer.NewSystemViewerContext(t.Context())
	require.Equal(t, "CONFIRMED", db.HcmPerExitCurrent.Query().OnlyX(ctx).State)
	require.Equal(t, 7, db.HcmPerHandoff.Query().CountX(ctx))
}
