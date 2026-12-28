// 从真实账号请求验证恢复、两家公司先后截止和凭据失效，使用实际停权处理器。
package server_test

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"go-wind-admin/app/admin/service/internal/data/ent"
	l "go-wind-admin/app/admin/service/internal/data/ent/hcmperaccesslink"
)

// TestPERExitCutRestoreHTTP 预约清退后正式确认再恢复主岗，旧令牌和旧权限都不复活。
func TestPERExitCutRestoreHTTP(t *testing.T) {
	a := newFormalExit52(t, formalApplicant0037{})
	agent := a.approvalAgent(t, "exit_execute")
	a.officer53(t, agent)
	user, login, tokens := a.readerSession(t)
	a.issue52(t)
	f := a.futureReader(t, user, login)
	_, _, future := f.scheduleTask(t)
	done := a.confirm51(t)
	f.assertTightened(t, future)
	// 使用正式更正流程补回主岗，回到在册也不能再使用原授权。
	last := a.last.AddDate(0, 0, 4).Format(time.DateOnly)
	sent := approvalConfirm(t, agent, correction53(done, last))
	approvalConfirm(t, a.checker, approvalAction(sent, "APPROVE"))
	assertCutSessionClosed(t, user, tokens)
	f.freshSession(t).call(t, perCapabilitiesPath, nil, 403)
}

// futureReader 通过本工作唯一的实名直授取预约对象。
func (a *formalExit52) futureReader(t *testing.T, user *fixture, login object) *futureCut {
	t.Helper()
	link := a.db.Client.HcmPerAccessLink.Query().Where(l.EmploymentID(a.job.ID), l.Kind("DIRECT_GRANT")).OnlyX(a.ctx)
	return &futureCut{a: a, user: user, login: login, link: link, grant: a.db.Client.HcmDirectGrant.GetX(a.ctx, link.GrantRowID)}
}

// assertCutSessionClosed 旧登录和同一登录的续期凭证必须同时失效。
func assertCutSessionClosed(t *testing.T, user *fixture, tokens object) {
	t.Helper()
	user.call(t, perCapabilitiesPath, nil, 401)
	user.call(t, "refresh-token", object{"grant_type": "refresh_token", "refresh_token": tokens["refresh_token"]}, 401)
}

// TestPERExitCutSharedHTTP 截止后旧会话失效，重登只能用另一公司可靠来源，第二次截止不再借第一份工作。
func TestPERExitCutSharedHTTP(t *testing.T) {
	x := startFormalWith0037(t, formalOptions0037{Extend: formalExitCatalog52})
	first := x.employ0037(t, formalApplicant0037{})
	second := x.employ0037(t, formalApplicant0037{Company: "co2", Existing: first.PersonID})
	a := x.prepareExit52(t, x.db.Client.HcmPerEmployment.GetX(x.ctx, first.ID))
	x.publishExitRule52(t, "co2")
	user, login, tokens := a.readerSession(t, second.ID)
	a.issue52(t)
	f := a.futureReader(t, user, login)
	_, _, future := f.scheduleTask(t)
	a.cutByJob52(t)
	// 单独检查旧会话，继续验证另一份工作实际可用。
	t.Run("旧会话", func(t *testing.T) { assertCutSessionClosed(t, user, tokens) })
	fresh := f.freshSession(t)
	checkPERProjection(t, fresh.call(t, perCapabilitiesPath, nil, 200), "roster")
	f.closeOtherJob(t, second, future)
	f.freshSession(t).call(t, perCapabilitiesPath, nil, 403)
}

// closeOtherJob 另一家公司随后也逾期批准，此时原件必须提前结束。
func (f *futureCut) closeOtherJob(t *testing.T, second *ent.HcmPerEmployment, future time.Time) {
	t.Helper()
	db, ctx := f.a.db.Client, f.a.ctx
	other := &formalExit52{formal0037: f.a.formal0037, job: db.HcmPerEmployment.GetX(ctx, second.ID), last: f.a.last}
	other.issue52(t)
	cut, _ := other.exitTask(t, second.ID)
	require.NotNil(t, cut.CutAt)
	require.True(t, cut.CutAt.Before(future))
	require.Equal(t, cut.CutAt, db.HcmDirectGrant.GetX(ctx, f.grant.ID).RevokedAt)
}
