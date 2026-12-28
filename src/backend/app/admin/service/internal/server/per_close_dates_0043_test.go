// 通过正式改期与原单关单核对历次修订预留及重放。
package server_test

import (
	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/per"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"go-wind-admin/app/admin/service/internal/data/ent"
	decision "go-wind-admin/app/admin/service/internal/data/ent/hcmperdecision"
	docket "go-wind-admin/app/admin/service/internal/data/ent/hcmperdocket"
	access "go-wind-admin/app/admin/service/internal/data/ent/hcmperentryaccess"
	instruction "go-wind-admin/app/admin/service/internal/data/ent/hcmperinstruction"
	n "go-wind-admin/app/admin/service/internal/data/ent/hcmpernumberhold"
	s "go-wind-admin/app/admin/service/internal/data/ent/hcmperseat"
)

// TestPER0043EarlyNoShowHTTP 提前批准后确未到，原日与新增片均只退一次。
func TestPER0043EarlyNoShowHTTP(t *testing.T) {
	f, _ := currentDates43(t, 1)
	f.approve(t, f.reader.call(t, datePath41+"submit", f.input(0, "early-absent"), 200))
	reasonVault0016(t, f.reader)
	q := cancel0017(f.ready, "NO_SHOW")
	q["reason"] = "本人及门店核实确实未到"
	require.Equal(t, "TERMINATED", approvalConfirm(t, f.reader, q)["execution"])
	f.reader.call(t, approvalPath+"change", q, 200)
	rows := f.dateSeats43(t)
	require.Len(t, rows, 2)
	for _, row := range rows {
		require.Equal(t, "RELEASED", row.State)
		require.Equal(t, rows[0].ReleaseRef, row.ReleaseRef)
	}
}

// TestPER0043DateChainStopHTTP 连续提前再推迟，分别保留原片或跨原日切出新尾片。
func TestPER0043DateChainStopHTTP(t *testing.T) {
	t.Run("两次提前再推迟一日", func(t *testing.T) { closeDateChain43(t, 2) })
	t.Run("提前再推迟跨过原日", func(t *testing.T) { closeDateChain43(t, 1) })
}

// closeDateChain43 从原单按日连续提前，推迟时重新核验证件再审批。
func closeDateChain43(t *testing.T, offset int) {
	t.Helper()
	f, v := currentDates43(t, offset)
	if offset == 2 {
		f.approve(t, f.reader.call(t, datePath41+"submit", f.input(1, "early-first"), 200))
	}
	f.approve(t, f.reader.call(t, datePath41+"submit", f.input(0, "early-again"), 200))
	f.delay43(t, v, 3-offset)
	db, ctx := f.x.db.Client, f.x.ctx
	before := f.dateSeats43(t)
	require.Len(t, before, 3)
	require.Equal(t, offset, db.HcmPerSeat.Query().Where(s.State("HELD")).CountX(ctx))
	require.Equal(t, 3-offset, db.HcmPerSeat.Query().Where(s.State("RELEASED")).CountX(ctx))
	// 独立处置及原号重放都不能覆盖推迟时的释放凭据。
	q := endRequest(f.blocked0043(t))
	q["reason"] = "原绑定永久结束，核实未到"
	f.replayDateStop43(t, q)
	f.x.stopProof0043(t, f.registeredExecution)
	f.checkDateReturns43(t, before)
}

// delay43 查阅原件后按新日重核，复用既有改期送审和审批入口。
func (f *dateFlow41) delay43(t *testing.T, v *intake0035, offset int) {
	t.Helper()
	day := f.today.AddDate(0, 0, offset).Format(time.DateOnly)
	d := f.x.db.Client.HcmPerDocket.GetX(f.x.ctx, f.docket.ID)
	photo, err := data.CurrentPhoto(d, per.IDExpiry, day, "MANUAL")
	require.NoError(t, err)
	viewKeyForAsset36(t, v.originals21, photo.Asset, photo.Edition)
	f.x.replayExpiry41(t, v, d, day)
	f.approve(t, v.submitDate41(t, d, day, "delay-final"))
}

// checkDateReturns43 旧片保持旧版本及凭据，剩余片与原单号额各退一次。
func (f *dateFlow41) checkDateReturns43(t *testing.T, before []*ent.HcmPerSeat) {
	t.Helper()
	db, ctx := f.x.db.Client, f.x.ctx
	rows := f.dateSeats43(t)
	require.Len(t, rows, len(before))
	for i, r := range before {
		require.Equal(t, r.ID, rows[i].ID)
		require.Equal(t, "RELEASED", rows[i].State)
		// 已退过的版本与证据不可被新的关闭命令覆盖。
		if r.State == "RELEASED" {
			require.Equal(t, r.Version, rows[i].Version)
			require.Equal(t, r.ReleaseRef, rows[i].ReleaseRef)
		} else {
			require.Equal(t, r.Version+1, rows[i].Version)
		}
	}
	require.Zero(t, db.HcmPerSeat.Query().Where(s.State("HELD")).CountX(ctx))
	require.Equal(t, f.before.ID, db.HcmPerNumberHold.Query().Where(n.State("RETURNED")).OnlyX(ctx).RevisionID)
}

// currentDates43 初审采用证件有效的核验结论，供推迟时按新日重新查验。
func currentDates43(t *testing.T, offset int) (*dateFlow41, *intake0035) {
	t.Helper()
	x := startFormalWith0037(t, formalOptions0037{Today: time.Now().UTC().Format(time.DateOnly)})
	today, err := time.Parse(time.DateOnly, x.firstDay)
	require.NoError(t, err)
	x.prepareApplicant0037(t, formalApplicant0037{Entry: today.AddDate(0, 0, offset).Format(time.DateOnly)})
	d := x.register0037(t)
	v, ready := approveCurrent0037(t, x, d)
	// 按当前获批修订发起同一原单的后续动作。
	row := x.db.Client.HcmPerDocket.GetX(x.ctx, d.ID)
	sample := &takeoverSample{approvalEnv: v.approvalEnv, officer: v.reader, docket: row, before: x.db.Client.HcmRevision.GetX(x.ctx, row.RevisionID)}
	a := &registeredExecution{takeoverSample: sample, ready: ready}
	a.enableArrival42(t)
	return &dateFlow41{a, x, today}, v
}

// dateSeats43 只核本次入职及其全部改期，排除启用上级已有的在职席位。
func (f *dateFlow41) dateSeats43(t *testing.T) []*ent.HcmPerSeat {
	t.Helper()
	db, ctx := f.x.db.Client, f.x.ctx
	var ids []int64
	err := db.HcmPerDocket.Query().Where(docket.RootCaseID(f.docket.CaseID)).Select(docket.FieldRevisionID).Scan(ctx, &ids)
	require.NoError(t, err)
	return db.HcmPerSeat.Query().Where(s.RevisionIDIn(ids...)).Order(ent.Asc(s.FieldID)).AllX(ctx)
}

// replayDateStop43 改期保留多代原指令，核对每一代都已封止且只签一份决定。
func (f *dateFlow41) replayDateStop43(t *testing.T, q object) {
	t.Helper()
	require.Equal(t, "TERMINATED", approvalConfirm(t, f.checker, q)["execution"])
	f.checker.call(t, approvalPath+"change", q, 200)
	db, ctx := f.x.db.Client, f.x.ctx
	v := db.HcmPerDecision.Query().Where(decision.RevisionID(f.before.ID)).OnlyX(ctx)
	require.Equal(t, "TERMINATE", v.Kind)
	require.NotNil(t, v.ExecutionID)
	all := db.HcmPerInstruction.Query().Where(instruction.ExecutionID(*v.ExecutionID)).AllX(ctx)
	require.Greater(t, len(all), 1)
	for _, row := range all {
		require.NotNil(t, row.SealedAt)
	}
	// 本人入口仍按整单取消计期，原号额已退回。
	require.Equal(t, "CANCELLED", db.HcmPerDocket.GetX(ctx, f.docket.ID).Stage)
	require.Equal(t, "RETURNED", db.HcmPerNumberHold.Query().Where(n.RevisionID(f.before.ID)).OnlyX(ctx).State)
	a := db.HcmPerEntryAccess.Query().Where(access.CaseID(f.docket.CaseID), access.StateNEQ("INVALID")).OnlyX(ctx)
	require.Equal(t, "CANCELLED", a.State)
	require.NotNil(t, a.ExpiresAt)
	require.NotNil(t, v.DecidedAt)
	require.True(t, v.DecidedAt.Add(30*24*time.Hour).Equal(*a.ExpiresAt))
}
