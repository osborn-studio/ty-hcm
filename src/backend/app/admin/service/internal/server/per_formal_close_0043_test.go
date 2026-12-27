// 独立终止在正式原单核清本人是否已来，绝不能把来过的人记为未入职。
package server_test

import (
	"crypto/rand"
	"encoding/json"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperarrival"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperdecision"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperevidence"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmpernumberhold"
	binding "go-wind-admin/app/admin/service/internal/data/ent/hcmpersonbinding"
	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/app/admin/service/internal/perstore"
	"go-wind-admin/app/admin/service/internal/roles"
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

// TestPER0043FormalEndAttendance 没有出勤核实和交接时，即使确有永久障碍也不能关闭。
func TestPER0043FormalEndAttendance(t *testing.T) {
	x, a := approved0043(t)
	report := a.append42(t, a.arrivalWrite42(t))
	b := a.blocked0043(t)
	q := endRequest(b)
	q["reason"] = "已到店但未生效，原经办绑定永久结束"
	a.checker.call(t, approvalPath+"preview", q, 409)
	db, ctx := x.db.Client, x.ctx
	require.Zero(t, db.HcmPerDecision.Query().Where(hcmperdecision.RevisionID(a.before.ID)).CountX(ctx))
	require.Equal(t, "RESERVED", db.HcmPerNumberHold.Query().Where(hcmpernumberhold.RevisionID(a.before.ID)).OnlyX(ctx).State)
	require.Equal(t, "REPORT", db.HcmPerArrival.GetX(ctx, report.ID).Kind)
	// 正式逐日登记后可关入职，跟进本身不得自动结清。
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

// attendance0043 当次经办核实实际工作日并按 0038 留下本人、门店和考勤记录的跟进凭据。
func (x *formal0037) attendance0043(t *testing.T, a *registeredExecution, r *ent.HcmPerArrival) int64 {
	t.Helper()
	u := configActor11(t, a.officer).User
	user := roles.Actor{TenantID: u.TenantID, BookID: u.BookID, UserID: u.UserID, MembershipID: u.MembershipID, Epoch: u.Epoch, Choice: u.Choice}
	var ids []int64
	res := roles.AttemptTransaction(x.ctx, x.db.Client, func(tx *ent.Tx) error {
		if _, err := roles.LockPersonnel(x.ctx, tx, user, roles.AccountOperation{Write: true}); err != nil {
			return err
		}
		d := a.docket
		p, err := tx.HcmPersonBinding.Query().Where(binding.UserID(int64(u.UserID)), binding.EndedAtIsNil()).Only(x.ctx)
		if err != nil {
			return err
		}
		// 跟进由独立的当次实名命令登记，沿用真实报到，不代替终止签署。
		actor := data.FollowupActor{Member: int64(u.MembershipID), Binding: p.ID, Key: p.PersonKey}
		ids, err = x.followup0043(tx, d, r, actor)
		return err
	})
	require.NoError(t, res.Err)
	require.Len(t, ids, 1)
	return ids[0]
}

// followup0043 只使用正式的跟进仓储及同一原单的报到日。
func (x *formal0037) followup0043(tx *ent.Tx, d *ent.HcmPerDocket, r *ent.HcmPerArrival, a data.FollowupActor) ([]int64, error) {
	c, err := tx.HcmCommand.Create().SetTenantID(d.TenantID).SetBookID(d.BookID).SetActorKey(a.Key).SetActionCode("PER_FOLLOWUP").
		SetObjectKey(d.SubjectKey).SetRequestKey(rand.Text()).SetRequestDigest(r.BasisDigest).SetTraceID(rand.Text()).SetOutcome("ACCEPTED").SetResultRef("accepted").Save(x.ctx)
	if err != nil {
		return nil, err
	}
	a.Command = c.ID
	day := r.ActualDay.Format(time.DateOnly)
	period, err := per.BusinessPeriod(day, day)
	if err != nil {
		return nil, err
	}
	// 人工跟进保留承接人和原始工作日，明确凭据并未产生结算回执。
	q := data.FollowupRequest{Source: perstore.FollowupSource{TenantID: d.TenantID, Episode: r.EpisodeKey, Kind: "ATTENDANCE", Origin: r.ProofRef},
		BookID: d.BookID, CaseID: d.CaseID, RevisionID: d.RevisionID, Company: d.CompanyKey, Subject: d.SubjectKey, ArrivalID: r.ID,
		OwnerMember: a.Member, Period: period, Zone: x.book.TimeZone, Proof: "attendance-evidence", Actor: a, At: time.Now().UTC()}
	return data.RegisterFollowups(x.ctx, tx, q)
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
