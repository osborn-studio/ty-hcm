// 预约在未来结束的来源在停权时仍有效，须按实际停权时刻收紧并在取消或改期后保持失效。
package server_test

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"go-wind-admin/app/admin/service/internal/data/ent"
	glink "go-wind-admin/app/admin/service/internal/data/ent/hcmperaccesslink"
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
	link := a.db.Client.HcmPerAccessLink.Query().Where(glink.EmploymentID(a.job.ID), glink.Kind("DIRECT_GRANT")).OnlyX(a.ctx)
	return &futureCut{a: a, user: user, login: login, link: link, grant: a.db.Client.HcmDirectGrant.GetX(a.ctx, link.GrantRowID)}
}

// scheduleTask 取当前安排和意图，并把授权预约撤销排在截止之后一天。
func (f *futureCut) scheduleTask(t *testing.T) (*ent.HcmPerExitCurrent, *ent.HcmPerDelivery, time.Time) {
	t.Helper()
	cut, task := f.a.exitTask(t, f.a.job.ID)
	future := task.NextAt.Add(24 * time.Hour)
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
