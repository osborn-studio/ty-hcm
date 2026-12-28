// 到期停权必须在企业锁之前发现预约撤回的委托双方。
package server_test

import (
	"crypto/rand"
	"testing"
	"time"

	"entgo.io/ent/dialect/sql"
	"github.com/lib/pq"
	"github.com/stretchr/testify/require"

	"go-wind-admin/app/admin/service/internal/allocation"
	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/data/ent"
	e "go-wind-admin/app/admin/service/internal/data/ent/hcmaccountepoch"
	d "go-wind-admin/app/admin/service/internal/data/ent/hcmperdocket"
	b "go-wind-admin/app/admin/service/internal/data/ent/hcmpersonbinding"
	"go-wind-admin/app/admin/service/internal/grantbasis"
	"go-wind-admin/app/admin/service/internal/roles"
)

// TestPERExitCutPrelock 委托人未参与原单，只有受托人离职工作上的委托会引入其账号。
func TestPERExitCutPrelock(t *testing.T) {
	a := newFormalExit52(t, formalApplicant0037{})
	q := a.cutDelegation(t)
	store, actor := sourceStore(t, a.fixture)
	id, err := store.ReceiveDelegation(t.Context(), actor, q)
	ensure(t, err)
	a.issue52(t)
	cut, task := a.exitTask(t, a.job.ID)
	// 委托已预约在实际截止后撤回，当前仍应按原委托双方预锁。
	q.Key, q.Prior, q.Version = rand.Text(), id, 1
	q.Withdraw, q.WithdrawAt = true, task.NextAt.Add(24*time.Hour)
	_, err = store.ReceiveDelegation(t.Context(), actor, q)
	ensure(t, err)
	a.checkCutLocks(t, task, q)
	a.choose0037(t, cut.LastDay.AddDate(0, 0, 1).Format(time.DateOnly))
	ensure(t, a.runCut(t, task))
	require.True(t, a.db.Client.HcmDelegation.GetX(a.ctx, id).RevokedAt.Before(q.WithdrawAt))
}

// cutDelegation 通过已有账号和直授入口准备受托范围，由内部委托受理事务登记工作来源。
func (a *formalExit52) cutDelegation(t *testing.T) allocation.DelegationFact {
	t.Helper()
	a.approvalAgent(t, "exit_approve")
	id, _ := a.newExitReader(t)
	a.grant52(t, id, "exit_approve")
	binding := a.db.Client.HcmPersonBinding.Query().Where(b.UserID(id)).OnlyIDX(a.ctx)
	return allocation.DelegationFact{Key: rand.Text(), Principal: grantParty(t, a.fixture, "m3"), Delegate: allocation.GrantParty{User: uint32(id), Binding: binding},
		Business: "PER", Node: "approve", Scope: []string{"a"}, From: time.Now().UTC().Add(time.Minute), Until: time.Now().UTC().AddDate(0, 0, 7),
		Source: "exit-cut", Edition: "v1", Approval: "confirmed", Evidence: grantbasis.Evidence{Proof: "work", Jobs: []int64{a.job.ID}}}
}

// checkCutLocks 原单锁前发现两人，并从另一连接验证委托人代次已经被预锁。
func (a *formalExit52) checkCutLocks(t *testing.T, task *ent.HcmPerDelivery, q allocation.DelegationFact) {
	t.Helper()
	db, ctx := a.db.Client, a.ctx
	row := db.HcmPerDocket.Query().Where(d.RevisionID(*task.RevisionID), d.Kind("EXIT")).OnlyX(ctx)
	scope := &data.PERApprovalScope{Tenant: row.TenantID, Book: row.BookID, Case: row.CaseID}
	tx, err := db.Tx(ctx)
	ensure(t, err)
	defer func() { ensure(t, tx.Rollback()) }()
	ids, err := scope.Related(ctx, tx)
	ensure(t, err)
	require.Contains(t, ids, q.Delegate.User)
	require.Contains(t, ids, q.Principal.User)
	// 只取统一后台锁，尚未调用任何停权更新。
	_, err = roles.LockPersonnelJob(ctx, tx, task, scope.Related)
	ensure(t, err)
	a.checkEpochLock(t, q.Principal.User)
}

// checkEpochLock 第二事务不等待，必须得到 PostgreSQL 行锁冲突。
func (a *formalExit52) checkEpochLock(t *testing.T, user uint32) {
	t.Helper()
	tx, err := a.db.Client.Tx(a.ctx)
	ensure(t, err)
	defer func() { ensure(t, tx.Rollback()) }()
	_, err = tx.HcmAccountEpoch.Query().Where(e.ID(int64(user))).ForUpdate(sql.WithLockAction(sql.NoWait)).Only(a.ctx)
	var conflict *pq.Error
	require.ErrorAs(t, err, &conflict)
	require.Equal(t, pq.ErrorCode("55P03"), conflict.Code)
}
