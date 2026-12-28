// 0071 以同一份正式入职单复核锁日、亲验、终止与按实日重审。
package server_test

import (
	"fmt"
	"github.com/stretchr/testify/require"
	a71 "go-wind-admin/app/admin/service/internal/data/ent/hcmperarrival"
	s71 "go-wind-admin/app/admin/service/internal/data/ent/hcmperseat"
	"testing"
	"time"
)

// TestPER0071Reapprove 先取得终止预览，解锁后旧凭据不得关单或退编退号。
func TestPER0071Reapprove(t *testing.T) {
	f, report := blocked71(t, nil)
	q := f.stopPreview71(t)
	f.restoreDate41(t)
	f.invalid71(t, q)
	f.reader.call(t, datePath41+"submit", f.input(0, "expired-inspection"), 409)
	f.signVisit(t, f.reader, report)
	// 重新查验后只补两天，独立重审才实占。
	submit := f.input(0, "after-restore")
	child := f.reader.call(t, datePath41+"submit", submit, 200)
	require.Equal(t, child["caseId"], f.reader.call(t, datePath41+"submit", submit, 200)["caseId"])
	extra := f.db.Client.HcmPerSeat.Query().Where(s71.RevisionID(childRevision41(t, f.x, child))).OnlyX(f.x.ctx)
	require.Equal(t, "HELD", extra.State)
	require.Equal(t, 24, extra.ValidFrom.Day())
	require.Equal(t, 26, extra.ValidUntil.Day())
	f.approve(t, child)
	f.checkEntry(t, child)
}

// blocked71 按账套时钟选下一月，推进真实企业锁时刻，避免依赖运行当天是几号。
func blocked71(t *testing.T, prepare func(*formal0037)) (*dateFlow41, object) {
	now := time.Now().UTC()
	actual := time.Date(now.Year(), now.Month()+1, 24, 0, 0, 0, 0, time.UTC)
	day := func(n int) string { return actual.AddDate(0, 0, n).Format(time.DateOnly) }
	extend := func(items []object) []object { return followupHandleExtend(dateCatalog41(items)) }
	x := startFormalWith0037(t, formalOptions0037{Extend: extend})
	x.prepareApplicant0037(t, formalApplicant0037{Entry: day(2)})
	if prepare != nil {
		prepare(x)
	}
	x.authorize71(t, actual)
	f := x.approval71(t, actual)
	require.Equal(t, 26, f.before.BusinessDate.Day())

	// 实际日与补报日分开，报到和亲验均须保留。
	x.firstDay = day(0)
	arrivalLock44(t, x, f.registeredExecution, x.firstDay)
	x.choose0037(t, day(1))
	report := f.report42(t, x.firstDay, "45")
	f.signVisit(t, f.reader, report)
	f.reader.call(t, datePath41+"submit", f.input(0, "blocked-date"), 409)
	f.blockedFacts71(t, report)
	return f, report
}

// blockedFacts71 回查原审批、到店事实、亲验与原号额，未送成不得建立新审批。
func (f *dateFlow41) blockedFacts71(t *testing.T, report object) {
	db, ctx := f.db.Client, f.x.ctx
	f.checkDateLock(t)
	row := f.arrivalRow42(t, report)
	require.Equal(t, 24, row.ActualDay.Day())
	require.Equal(t, 25, row.CreatedAt.In(f.x.zone).Day())
	require.NotEmpty(t, row.ProofRef)
	check := db.HcmPerArrival.Query().Where(a71.Kind("INSPECT"), a71.PriorID(row.ID)).OnlyX(ctx)
	require.Equal(t, 25, check.InspectedAt.In(f.x.zone).Day())
	// 只保留原计划的预占，无待审改期。
	require.Equal(t, "0", f.checker.call(t, approvalPath+"desk", object{"tab": "pending"}, 200)["pending"])
	require.Equal(t, "RESERVED", db.HcmPerNumberHold.Query().OnlyX(ctx).State)
	seats := f.dateSeats43(t)
	require.Len(t, seats, 1)
	require.Equal(t, 26, seats[0].ValidFrom.Day())
	require.Equal(t, "HELD", seats[0].State)
	f.reader.call(t, approvalPath+"preview", cancel0017(f.ready, "NO_SHOW"), 409)
}

// stopPreview71 已核交接及原执行没有尝试，独立处置人才能取得本版凭据。
func (f *dateFlow41) stopPreview71(t *testing.T) object {
	q := endRequest(f.ready)
	q["executionVersion"] = fmt.Sprint(originalExecution41(t, f.x, f.docket).Version)
	q["reason"] = "实到日持续锁定，已核实未生效"
	return pendingAction(t, f.checker, q)
}

// authorize71 给正式经办和处置人原有职责覆盖合成办理月。
func (x *formal0037) authorize71(t *testing.T, actual time.Time) {
	perDirect(t, x.fixture, float64(x.maker.User.UserID), "arrival")
	perDirect(t, x.fixture, x.account, "terminate")
	perDirect(t, x.fixture, float64(x.maker.User.UserID), "execute")
	x.extend71(actual)
}

// extend71 直授夹具仅覆盖一天，办理窗口需延长至计划日之后。
func (x *formal0037) extend71(actual time.Time) {
	end := actual.AddDate(0, 0, 4)
	x.db.Client.HcmDirectGrant.Update().SetValidUntil(end).SetDateTo(end).ExecX(x.ctx)
}

// approval71 先走本人激活及材料核验，23 日再由独立审批人打开原件批准。
func (x *formal0037) approval71(t *testing.T, actual time.Time) *dateFlow41 {
	d := x.register0037(t)
	v := x.fill0037(t, d)
	sent := v.submitted0037(t)
	x.choose0037(t, actual.AddDate(0, 0, -1).Format(time.DateOnly))
	v.view(t, v.checker, sent)
	ready := approvalConfirm(t, v.checker, approvalAction(sent, "APPROVE"))
	// 由本次批准的原单组装后续实际日申请。
	row := x.db.Client.HcmPerDocket.GetX(x.ctx, d.ID)
	sample := &takeoverSample{approvalEnv: v.approvalEnv, officer: v.reader, docket: row, before: x.db.Client.HcmRevision.GetX(x.ctx, row.RevisionID)}
	return &dateFlow41{&registeredExecution{takeoverSample: sample, ready: ready}, x, actual}
}

// invalid71 重放旧签署只回原冲突，失效决定必须绑定原受阻版本而非恢复后的版本。
func (f *dateFlow41) invalid71(t *testing.T, q object) {
	f.checker.call(t, approvalPath+"change", q, 409)
	f.checker.call(t, approvalPath+"change", q, 409)
	db, ctx := f.db.Client, f.x.ctx
	d := db.HcmPerDecision.Query().OnlyX(ctx)
	require.Equal(t, "INVALID", d.State)
	require.Equal(t, "TERMINATE", d.Kind)
	require.Equal(t, q["executionVersion"], fmt.Sprint(*d.ExecutionVersion))
	b := db.HcmPerEvidence.GetX(ctx, *d.BlockID)
	require.Equal(t, *d.ExecutionVersion, b.Edition)
	require.Equal(t, fmt.Sprintf("BLOCK-%d-%d", *d.ExecutionID, *d.InstructionGeneration), b.EventKey)
	require.Equal(t, b.Digest, d.BasisDigest)
	require.Equal(t, "READY", originalExecution41(t, f.x, f.docket).State)
	require.Equal(t, "RESERVED", db.HcmPerNumberHold.Query().OnlyX(ctx).State)
}
