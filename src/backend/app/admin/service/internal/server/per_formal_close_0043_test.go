// 独立终止在正式原单核清本人是否已来，绝不能把来过的人记为未入职。
package server_test

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperarrival"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperdecision"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperfollowup"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperevidence"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmpernumberhold"
)

// blocked0043 以原绑定确实结束作为永久事由，受阻登记人与独立终止人分开。
func (a *registeredExecution) blocked0043(t *testing.T) object {
	t.Helper()
	perDirect(t, a.fixture, a.account, "terminate")
	reasonVault0016(t, a.checker)
	a.officer = a.approvalAgent(t, "execute", "entry")
	a.closeBinding16(t)
	blocked := approvalConfirm(t, a.officer, entryAction(a.ready, "BLOCK"))
	require.Equal(t, "BLOCKED", blocked["execution"])
	require.Equal(t, "PER_IDENTITY_LOST", blocked["issue"])
	return blocked
}

// TestPER0043FormalEndAbsent 确未到且已受阻时，不能执行普通未入职，须由独立人员核清终止。
func TestPER0043FormalEndAbsent(t *testing.T) {
	x, a := approved0043(t)
	b := a.blocked0043(t)
	a.officer.call(t, approvalPath+"preview", cancel0017(b, "NO_SHOW"), 409)
	q := endRequest(b)
	q["reason"] = "已核实未到且原经办绑定永久结束"
	x.closed0043(t, a, q)
	require.Equal(t, "ABSENT", x.stopProof0043(t, a)["state"])
	require.Zero(t, x.db.Client.HcmPerArrival.Query().Where(hcmperarrival.CaseID(a.docket.CaseID)).CountX(x.ctx))
}

// TestPER0043FormalEndAttendance 报到同事务留下当日跟进，终止只引用该交接并保留事实。
func TestPER0043FormalEndAttendance(t *testing.T) {
	x, a := approved0043(t)
	report := a.arrivalRow42(t, a.report42(t, a.before.BusinessDate.Format(time.DateOnly), "45"))
	b := a.blocked0043(t)
	q := endRequest(b)
	q["reason"] = "已到店但未生效，原经办绑定永久结束"
	a.checker.call(t, approvalPath+"preview", q, 200)
	db, ctx := x.db.Client, x.ctx
	require.Zero(t, db.HcmPerDecision.Query().Where(hcmperdecision.RevisionID(a.before.ID)).CountX(ctx))
	require.Equal(t, "RESERVED", db.HcmPerNumberHold.Query().Where(hcmpernumberhold.RevisionID(a.before.ID)).OnlyX(ctx).State)
	require.Equal(t, "REPORT", db.HcmPerArrival.GetX(ctx, report.ID).Kind)
	// 正式逐日登记后可关入职，跟进本身不得自动结清。
	// 报到入口已在同一事务登记当日本人的按日跟进。
	id := x.attendance0043(t, a, report)
	x.closed0043(t, a, q)
	stop := x.stopProof0043(t, a)
	require.Equal(t, "REPORT", stop["state"])
	require.EqualValues(t, report.ID, stop["report"])
	require.EqualValues(t, id, stop["handoff"])
	require.Equal(t, "PENDING", db.HcmPerFollowup.GetX(ctx, id).Status)
	require.Equal(t, "REPORT", db.HcmPerArrival.Query().Where(hcmperarrival.CaseID(a.docket.CaseID)).OnlyX(ctx).Kind)
}

// stopProof0043 从原指令关单证据回查实际处置，不靠申请原因推测。
func (x *formal0037) stopProof0043(t *testing.T, a *registeredExecution) object {
	t.Helper()
	proof := x.db.Client.HcmPerEvidence.Query().Where(hcmperevidence.RevisionID(a.before.ID), hcmperevidence.EventKeyHasPrefix("CLOSE-")).OnlyX(x.ctx)
	var data struct {
		Stop object `json:"stop"`
	}
	require.NoError(t, json.Unmarshal(proof.Basis, &data))
	require.Equal(t, true, data.Stop["returnNumber"])
	require.Equal(t, true, data.Stop["returnSeat"])
	return data.Stop
}

// attendance0043 回读报到入口在同事务登记的当日跟进，不再手插命令。
func (x *formal0037) attendance0043(t *testing.T, a *registeredExecution, r *ent.HcmPerArrival) int64 {
	t.Helper()
	row := x.db.Client.HcmPerFollowup.Query().Where(hcmperfollowup.ArrivalID(r.ID)).OnlyX(x.ctx)
	require.Equal(t, "ATTENDANCE", row.Kind)
	require.Equal(t, "PENDING", row.Status)
	return row.ID
}

// closed0043 回读正式终止及退号，不回写未入职决定。
func (x *formal0037) closed0043(t *testing.T, a *registeredExecution, q object) {
	t.Helper()
	require.Equal(t, "TERMINATED", approvalConfirm(t, a.checker, q)["execution"])
	a.checker.call(t, approvalPath+"change", q, 200)
	db, ctx := x.db.Client, x.ctx
	d := db.HcmPerDecision.Query().Where(hcmperdecision.RevisionID(a.before.ID)).OnlyX(ctx)
	require.Equal(t, "TERMINATE", d.Kind)
	require.Equal(t, "CANCELLED", db.HcmPerDocket.GetX(ctx, a.docket.ID).Stage)
	x.returned0043(t, a.docket, d)
}
