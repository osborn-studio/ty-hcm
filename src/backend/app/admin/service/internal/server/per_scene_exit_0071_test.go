package server_test

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	s "go-wind-admin/app/admin/service/internal/data/ent/hcmpersegment"
	"go-wind-admin/pkg/entgo/viewer"
)

// TestPER0071PastSupport 以今天为26日，补录24日离职，原支援25日自然结束。
func TestPER0071PastSupport(t *testing.T) {
	a := &transferEnv{termEnv: prepareTermCatalog(t, supportCatalog52)}
	a.day = a.day.AddDate(0, 0, -3)
	a.db.Client.HcmDirectGrant.Update().SetDateFrom(a.day.AddDate(0, 0, -5)).AddVersion(1).ExecX(viewer.NewSystemViewerContext(t.Context()))
	a.priorJob(t)
	a.receivingOrg(t)
	a.allowPeriod(t, "", "")
	for _, store := range []string{"a", "b"} {
		a.exitStoreGrant(t, a.userID, "secondment", store)
		a.exitStoreGrant(t, a.account, "secondment_approve", store)
	}
	// 接收店只能查自己的支援段，不能用主岗代替。
	a.exitStoreGrant(t, a.account, "roster", "b")
	a.call(t, loanPath+"publish", a.crossRule15(t, "secondment", "b"), 200)
	a.loanApply(t, a.loanSpec(t))
	a.day = a.day.AddDate(0, 0, 2)
	a.finishPastSupport71(t)
}

// finishPastSupport71 同一接收店在离职前后读相同两日，确认不延长也不误删。
func (a *transferEnv) finishPastSupport71(t *testing.T) {
	c := &closing0017{termEnv: a.termEnv}
	c.visibleLoan52(t, -1, 1)
	c.visibleLoan52(t, 0, 1)
	// 补录离职时先核对预览中的支援末日，再确认执行。
	c = a.reviewSupport52(t)
	q := entryAction(c.ready, "CONFIRM_EXIT")
	preview := c.officer.call(t, approvalPath+"preview", q, 200)
	require.Equal(t, a.day.AddDate(0, 0, -1).Format(time.DateOnly), preview["assignmentLast"])
	out := approvalConfirm(t, c.officer, q)
	// 核实离职已生效，接收店仅能查到截止日前的支援。
	require.Equal(t, "APPLIED", out["execution"])
	c.visibleLoan52(t, -1, 1)
	c.visibleLoan52(t, 0, 0)
	c.roster52(t, a.day, 0)
	row := a.db.Client.HcmPerSegment.Query().Where(s.Kind("SECONDMENT")).OnlyX(viewer.NewSystemViewerContext(t.Context()))
	require.NotNil(t, row.ValidUntil)
	require.Equal(t, a.day, row.ValidUntil.UTC())
}
