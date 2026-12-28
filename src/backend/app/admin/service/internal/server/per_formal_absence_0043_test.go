// 正式发单的未入职核实只用原单和当次真实决定，不能读取旧到岗件。
package server_test

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperarrival"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperdecision"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperentryaccess"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperinstruction"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmpernumberhold"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperseat"
)

// approved0043 从正式配置和新发单开始，不预置待到岗或关闭依据。
func approved0043(t *testing.T) (*formal0037, *registeredExecution) {
	t.Helper()
	x := startFormal0037(t)
	d := x.register0037(t)
	v, ap := x.approve0037(t, d)
	perDirect(t, v.fixture, float64(x.maker.User.UserID), "execute")
	reasonVault0016(t, v.reader)
	row := x.db.Client.HcmPerDocket.GetX(x.ctx, d.ID)
	rev := x.db.Client.HcmRevision.GetX(x.ctx, row.RevisionID)
	sample := &takeoverSample{approvalEnv: v.approvalEnv, officer: v.reader, docket: row, before: rev}
	return x, &registeredExecution{takeoverSample: sample, ready: ap}
}

// TestPER0043FormalNoShow 一名到岗确认人签署即可，重放不再领号和签署。
func TestPER0043FormalNoShow(t *testing.T) {
	x, a := approved0043(t)
	db, ctx, d := x.db.Client, x.ctx, a.docket
	q := cancel0017(a.ready, "NO_SHOW")
	q["reason"] = "已向本人和本店核实确未到岗"
	require.Equal(t, "TERMINATED", approvalConfirm(t, a.officer, q)["execution"])
	a.officer.call(t, approvalPath+"change", q, 200)
	require.Equal(t, "CANCELLED", db.HcmPerDocket.GetX(ctx, d.ID).Stage)
	row := db.HcmPerArrival.Query().Where(hcmperarrival.CaseID(d.CaseID)).OnlyX(ctx)
	decision := db.HcmPerDecision.Query().Where(hcmperdecision.RevisionID(d.RevisionID)).OnlyX(ctx)
	// 单人确认不生成审批或第二位核对人。
	require.Equal(t, "NO_SHOW", row.Kind)
	require.Nil(t, row.ActualDay)
	require.NotNil(t, decision.ReasonRef)
	require.Equal(t, decision.ReasonRef, row.ReasonRef)
	require.Equal(t, decision.CommandID, row.CommandID)
	require.Nil(t, decision.CheckMemberID)
	x.returned0043(t, d, decision)
}

// returned0043 退回本单保留并保留本人三十天查询期。
func (x *formal0037) returned0043(t *testing.T, d *ent.HcmPerDocket, v *ent.HcmPerDecision) {
	t.Helper()
	db, ctx := x.db.Client, x.ctx
	require.NotNil(t, v.ExecutionID)
	require.NotNil(t, db.HcmPerInstruction.Query().Where(hcmperinstruction.ExecutionID(*v.ExecutionID)).OnlyX(ctx).SealedAt)
	require.Equal(t, "RETURNED", db.HcmPerNumberHold.Query().Where(hcmpernumberhold.RevisionID(d.RevisionID)).OnlyX(ctx).State)
	require.Equal(t, "RELEASED", db.HcmPerSeat.Query().Where(hcmperseat.RevisionID(d.RevisionID)).OnlyX(ctx).State)
	// 激活会留存原 PENDING 入口的失效历史，只有当前本人入口开始取消计期。
	access := db.HcmPerEntryAccess.Query().Where(hcmperentryaccess.CaseID(d.CaseID), hcmperentryaccess.StateNEQ("INVALID")).OnlyX(ctx)
	require.Equal(t, "CANCELLED", access.State)
	require.NotNil(t, access.ExpiresAt)
	require.NotNil(t, v.DecidedAt)
	require.True(t, v.DecidedAt.Add(30*24*time.Hour).Equal(*access.ExpiresAt))
}

// TestPER0043FormalVisitRejects 已报到但尚未亲验，也不能按未到确认。
func TestPER0043FormalVisitRejects(t *testing.T) {
	x, a := approved0043(t)
	q := cancel0017(a.ready, "NO_SHOW")
	q["reason"] = "联系本人核实到岗"
	a.report42(t, a.before.BusinessDate.Format(time.DateOnly), "46")
	a.officer.call(t, approvalPath+"preview", q, 409)
	require.Equal(t, "ARRIVAL", x.db.Client.HcmPerDocket.GetX(x.ctx, a.docket.ID).Stage)
	require.Zero(t, x.db.Client.HcmPerDecision.Query().Where(hcmperdecision.RevisionID(a.before.ID)).CountX(x.ctx))
}
