// 最后一份工作截止时结束本人旧登录，有没有系统授权都一样。
package server_test

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"go-wind-admin/app/admin/service/internal/data"
	d "go-wind-admin/app/admin/service/internal/data/ent/hcmperdocket"
	"go-wind-admin/app/admin/service/internal/roles"
)

// loginEnded 旧登录和续期都不能再用，重新登录仍然可以。
func loginEnded(t *testing.T, a *formalExit52, user *fixture, login, tokens object) {
	t.Helper()
	user.call(t, perCapabilitiesPath, nil, 401)
	renew := object{"grant_type": "refresh_token", "refresh_token": tokens["refresh_token"]}
	user.call(t, "refresh-token", renew, 401)
	// 没有业务权限的人登录后是 403，不是 401。
	fresh, _ := a.loginHTTP(t, login)
	fresh.call(t, perCapabilitiesPath, nil, 403)
}

// TestPERExitCutLoginEnded 普通员工没有任何系统授权，离职截止后旧登录也要结束，重复执行不再升代。
func TestPERExitCutLoginEnded(t *testing.T) {
	a := newFormalExit52(t, formalApplicant0037{})
	id, login := a.newExitReader(t)
	user, tokens := a.loginHTTP(t, login)
	a.issue52(t)
	// 已经批准、还没到截止，照常能用。
	user.call(t, perCapabilitiesPath, nil, 403)
	before := a.db.Client.HcmAccountEpoch.GetX(a.ctx, id).Version
	task := a.cutByJob52(t)
	loginEnded(t, a, user, login, tokens)
	ensure(t, a.runCut(t, task))
	require.Equal(t, before+1, a.db.Client.HcmAccountEpoch.GetX(a.ctx, id).Version)
}

// TestPERExitCutLoginKept 还有另一份在职工作时不打断，最后一份也截止才结束登录。
func TestPERExitCutLoginKept(t *testing.T) {
	x := startFormalWith0037(t, formalOptions0037{Extend: formalExitCatalog52})
	first := x.employ0037(t, formalApplicant0037{})
	second := x.employ0037(t, formalApplicant0037{Company: "co2", Existing: first.PersonID})
	a := x.prepareExit52(t, first)
	x.publishExitRule52(t, "co2")
	_, login := a.newExitReader(t)
	user, tokens := a.loginHTTP(t, login)
	a.issue52(t)
	a.cutByJob52(t)
	user.call(t, perCapabilitiesPath, nil, 403)
	// 第二家公司也离职。
	lastLogin(t, x.lastJob(second.ID), user, login, tokens)
}

// TestPERExitCutLoginMerged 账号绑在保留的档案上，先离的是并入档案的工作，仍按同一个人判断。
func TestPERExitCutLoginMerged(t *testing.T) {
	a, root := mergedExitReader(t)
	a.publishExitRule52(t, "co2")
	id, login := root.newExitReader(t)
	user, tokens := a.loginHTTP(t, login)
	// 并入档案的离职单也要先锁到保留档案上的账号。
	a.checkLoginLock(t, uint32(id))
	a.cutNow(t)
	user.call(t, perCapabilitiesPath, nil, 403)
	lastLogin(t, a.lastJob(root.job.ID), user, login, tokens)
}

// TestPERExitCutLoginAlias 最后离的是并入档案的工作，绑在保留档案上的登录也要结束。
func TestPERExitCutLoginAlias(t *testing.T) {
	a, root := mergedExitReader(t)
	a.publishExitRule52(t, "co2")
	_, login := root.newExitReader(t)
	user, tokens := a.loginHTTP(t, login)
	// 保留档案的工作先截止，并入档案的那份还在职。
	first := a.lastJob(root.job.ID)
	first.last = a.last.AddDate(0, 0, -1)
	first.issue52(t)
	first.cutNow(t)
	user.call(t, perCapabilitiesPath, nil, 403)
	a.cutNow(t)
	loginEnded(t, a, user, login, tokens)
}

// TestPERExitCutLoginLate 过了截止才批准的，批准当时就结束旧登录，不等定时任务。
func TestPERExitCutLoginLate(t *testing.T) {
	a := newFormalExit52(t, formalApplicant0037{})
	_, login := a.newExitReader(t)
	user, tokens := a.loginHTTP(t, login)
	sent := a.sent52(t)
	a.choose0037(t, a.last.AddDate(0, 0, 1).Format(time.DateOnly))
	// 还没批准，旧登录照常。
	user.call(t, perCapabilitiesPath, nil, 403)
	a.approved52(t, sent)
	loginEnded(t, a, user, login, tokens)
}

// checkLoginLock 停权前后台先锁住要结束登录的账号，避免和本人续期互相等待。
func (a *formalExit52) checkLoginLock(t *testing.T, user uint32) {
	t.Helper()
	_, task := a.exitTask(t, a.job.ID)
	row := a.db.Client.HcmPerDocket.Query().Where(d.RevisionID(*task.RevisionID), d.Kind("EXIT")).OnlyX(a.ctx)
	scope := &data.PERApprovalScope{Tenant: row.TenantID, Book: row.BookID, Case: row.CaseID}
	tx, err := a.db.Client.Tx(a.ctx)
	ensure(t, err)
	defer func() { ensure(t, tx.Rollback()) }()
	_, err = roles.LockPersonnelJob(a.ctx, tx, task, scope.Related)
	ensure(t, err)
	a.checkEpochLock(t, user)
}

// cutNow 推到这份工作截止的次日并停权，同一人可以还有另一份在途的离职。
func (a *formalExit52) cutNow(t *testing.T) {
	t.Helper()
	_, task := a.exitTask(t, a.job.ID)
	a.choose0037(t, a.last.AddDate(0, 0, 1).Format(time.DateOnly))
	ensure(t, a.runCut(t, task))
}

// lastJob 本人剩下的最后一份工作。
func (x *formal0037) lastJob(id int64) *formalExit52 {
	job := x.db.Client.HcmPerEmployment.GetX(x.ctx, id)
	return &formalExit52{formal0037: x, job: job, last: job.ValidFrom.AddDate(0, 0, 1)}
}

// lastLogin 最后一份工作办完离职并截止，旧登录随之结束。
func lastLogin(t *testing.T, b *formalExit52, user *fixture, login, tokens object) {
	t.Helper()
	b.issue52(t)
	_, task := b.exitTask(t, b.job.ID)
	ensure(t, b.runCut(t, task))
	loginEnded(t, b, user, login, tokens)
}
