// 预约在未来结束的来源在停权时仍有效，须按实际停权时刻收紧并在取消或改期后保持失效。
package server_test

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"go-wind-admin/app/admin/service/internal/data/ent"
	b "go-wind-admin/app/admin/service/internal/data/ent/hcmpergrantbasis"
)

// TestPERExitCutFutureSources 未来预约撤销的来源在截止停权后不得因取消或改期重新开放。
func TestPERExitCutFutureSources(t *testing.T) {
	t.Run("取消", func(t *testing.T) { testExitCutFutureCancel(t) })
	t.Run("改期", func(t *testing.T) { testExitCutFutureReschedule(t) })
}

// futureCut 保存一次未来预约撤销场景的离职、本人登录和本工作来源。
type futureCut struct {
	a     *formalExit52
	user  *fixture
	login object
	grant *ent.HcmDirectGrant
	link  *ent.HcmPerAccessLink
}

// newFutureCut 建正式离职当事人会话、完成离职批准并取本工作来源。
func newFutureCut(t *testing.T) *futureCut {
	t.Helper()
	a := newFormalExit52(t, formalApplicant0037{})
	user, login, _ := a.readerSession(t)
	a.issue52(t)
	return a.futureReader(t, user, login)
}

// scheduleTask 取当前安排和意图，并把授权预约撤销排在截止之后一天。
func (f *futureCut) scheduleTask(t *testing.T) (*ent.HcmPerExitCurrent, *ent.HcmPerDelivery, time.Time) {
	t.Helper()
	return f.scheduleAfter(t, 24*time.Hour)
}

// scheduleAfter 让共享原件的预约结束晚于本次要核对的所有截止代。
func (f *futureCut) scheduleAfter(t *testing.T, delay time.Duration) (*ent.HcmPerExitCurrent, *ent.HcmPerDelivery, time.Time) {
	t.Helper()
	cut, task := f.a.exitTask(t, f.a.job.ID)
	future := task.NextAt.Add(delay)
	q := directRequest(t, f.a.fixture, f.grant.UserID, "REVOKE")
	q["recordId"], q["recordVersion"], q["from"] = f.grant.ID, f.grant.Version, future.Format(time.RFC3339Nano)
	directCommit(t, f.a.fixture, q)
	return cut, task, future
}

// assertTightened 实际停权时刻写回安排，来源依据收紧到该时刻而非未来预约。
func (f *futureCut) assertTightened(t *testing.T, future time.Time) {
	t.Helper()
	cut, _ := f.a.exitTask(t, f.a.job.ID)
	require.NotNil(t, cut.CutAt)
	require.False(t, cut.CutAt.After(future))
	row := f.a.db.Client.HcmDirectGrant.GetX(f.a.ctx, f.grant.ID)
	require.WithinDuration(t, *cut.CutAt, *row.RevokedAt, time.Millisecond)
	basis := f.a.db.Client.HcmPerGrantBasis.Query().Where(b.AccessLinkID(f.link.ID)).OnlyX(f.a.ctx)
	require.WithinDuration(t, *cut.CutAt, *basis.EndAt, time.Millisecond)
	require.True(t, f.a.db.Client.HcmPerAccessLink.GetX(f.a.ctx, f.link.ID).EndedAt.After(*cut.CutAt))
}

// freshSession 以原账号重新登录，核对旧权限不能借新会话恢复。
func (f *futureCut) freshSession(t *testing.T) *fixture {
	t.Helper()
	fresh, _ := f.a.loginHTTP(t, f.login)
	return fresh
}

// testExitCutFutureCancel 原截止后取消关闭安排，但已收紧的来源不得让旧权限回来。
func testExitCutFutureCancel(t *testing.T) {
	f := newFutureCut(t)
	cut, task, future := f.scheduleTask(t)
	q := entryAction(f.a.ready, "CANCEL_EXIT")
	q["reason"] = "双方同意继续在岗"
	sent := approvalConfirm(t, f.a.reader, q)
	f.a.choose0037(t, cut.LastDay.AddDate(0, 0, 1).Format(time.DateOnly))
	ensure(t, f.a.runCut(t, task))
	f.assertTightened(t, future)
	approvalConfirm(t, f.a.reader, approvalAction(sent, "RECHECK_EXIT"))
	approvalConfirm(t, f.a.checker, approvalAction(sent, "APPROVE"))
	f.freshSession(t).call(t, perCapabilitiesPath, nil, 403)
}

// testExitCutFutureReschedule 跨日改期到未来后新安排在册，旧来源仍应保持已收紧状态。
func testExitCutFutureReschedule(t *testing.T) {
	f := newFutureCut(t)
	cut, task, future := f.scheduleTask(t)
	next := f.a.last.AddDate(0, 0, 3)
	q := entryAction(f.a.ready, "RESCHEDULE_EXIT")
	q["exitChange"], q["reason"] = object{"lastDay": next.Format(time.DateOnly)}, "调整最后工作日"
	sent := approvalConfirm(t, f.a.reader, q)
	f.a.choose0037(t, cut.LastDay.AddDate(0, 0, 1).Format(time.DateOnly))
	ensure(t, f.a.runCut(t, task))
	f.assertTightened(t, future)
	approvalConfirm(t, f.a.reader, approvalAction(sent, "RECHECK_EXIT"))
	approvalConfirm(t, f.a.checker, approvalAction(sent, "APPROVE"))
	f.freshSession(t).call(t, perCapabilitiesPath, nil, 403)
}

// TestPERExitCutSharedDelay 原工作已停权再延期，另一工作仍有效的会话不能因旧链接再次失效。
func TestPERExitCutSharedDelay(t *testing.T) {
	x := startFormalWith0037(t, formalOptions0037{Extend: formalExitCatalog52})
	first := x.employ0037(t, formalApplicant0037{})
	second := x.employ0037(t, formalApplicant0037{Company: "co2", Existing: first.PersonID})
	a := x.prepareExit52(t, x.db.Client.HcmPerEmployment.GetX(x.ctx, first.ID))
	user, login, tokens := a.readerSession(t, second.ID)
	a.issue52(t)
	f := a.futureReader(t, user, login)
	f.delayAfterCut(t, tokens)
	f.checkSecondCut(t)
}

// delayAfterCut 跨过原截止并实际收紧来源，核实旧登录已被收回后批准新的截止。
func (f *futureCut) delayAfterCut(t *testing.T, tokens object) {
	t.Helper()
	a := f.a
	cut, task, future := f.scheduleAfter(t, 5*24*time.Hour)
	q := entryAction(a.ready, "RESCHEDULE_EXIT")
	next := a.last.AddDate(0, 0, 3)
	q["exitChange"], q["reason"] = object{"lastDay": next.Format(time.DateOnly)}, "调整最后工作日"
	sent := approvalConfirm(t, a.reader, q)
	a.choose0037(t, cut.LastDay.AddDate(0, 0, 1).Format(time.DateOnly))
	ensure(t, a.runCut(t, task))
	assertCutSessionClosed(t, f.user, tokens)
	// 第一份来源确实提前结束，共享原件仍按预约时刻撤销。
	row := a.db.Client.HcmPerGrantBasis.Query().Where(b.AccessLinkID(f.link.ID)).OnlyX(a.ctx)
	require.True(t, row.EndAt.Before(future))
	require.WithinDuration(t, future, *a.db.Client.HcmDirectGrant.GetX(a.ctx, f.grant.ID).RevokedAt, time.Millisecond)
	approvalConfirm(t, a.reader, approvalAction(sent, "RECHECK_EXIT"))
	approvalConfirm(t, a.checker, approvalAction(sent, "APPROVE"))
}

// checkSecondCut 另一工作重登后，第二代成功回执不应改变账号代次、访问令牌或续期凭据。
func (f *futureCut) checkSecondCut(t *testing.T) {
	t.Helper()
	a := f.a
	cut, task := a.exitTask(t, a.job.ID)
	require.Nil(t, cut.CutAt)
	require.True(t, a.db.Client.HcmPerAccessLink.GetX(a.ctx, f.link.ID).EndedAt.After(task.NextAt))
	user, tokens := a.loginHTTP(t, f.login)
	checkPERProjection(t, user.call(t, perCapabilitiesPath, nil, 200), "roster")
	epoch := a.db.Client.HcmAccountEpoch.GetX(a.ctx, f.grant.UserID)
	// 跨到第二代截止，确认登录与刷新均继续使用另一份工作。
	a.choose0037(t, cut.LastDay.AddDate(0, 0, 1).Format(time.DateOnly))
	ensure(t, a.runCut(t, task))
	require.Equal(t, "SUCCESS", a.db.Client.HcmPerDelivery.GetX(a.ctx, task.ID).State)
	require.Equal(t, epoch.Version, a.db.Client.HcmAccountEpoch.GetX(a.ctx, epoch.ID).Version)
	assertInventorySession(t, &futureCut{a: a, user: user, login: f.login}, tokens, 200)
}
