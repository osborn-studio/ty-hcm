// 离职到期停权只经同一后台入口执行：到期一次、重复不再停、改期和撤销后的旧意图不执行。
package server_test

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/data/ent"
	gdirect "go-wind-admin/app/admin/service/internal/data/ent/hcmdirectgrant"
	glink "go-wind-admin/app/admin/service/internal/data/ent/hcmperaccesslink"
	d "go-wind-admin/app/admin/service/internal/data/ent/hcmperdelivery"
	c "go-wind-admin/app/admin/service/internal/data/ent/hcmperexitcurrent"
	"go-wind-admin/app/admin/service/internal/directory"
	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/app/admin/service/internal/roles"
	"go-wind-admin/app/admin/service/internal/scopeproof"
)

// exitCut52 在正式离职夹具上给本人一份以工作为来源的直授，停权前后的效果都限定这一份。
type exitCut52 struct {
	*formalExit52
	owner data.EntryOwner     // 离职当事人的账号
	grant *ent.HcmDirectGrant // 以本工作为来源的直授
	epoch int64               // 停权前的账号代次
}

// newExitCut52 正式入职后先取得工作来源的授权，再配置离职办理。
func newExitCut52(t *testing.T) *exitCut52 {
	t.Helper()
	a := newFormalExit52(t, formalApplicant0037{})
	x := &exitCut52{formalExit52: a, owner: a.known0037(t, a.job.PersonID).owner}
	x.grant = a.jobGrant(t, a.job.PersonID, a.job.ID)
	x.epoch = a.db.Client.HcmAccountEpoch.GetX(a.ctx, int64(x.owner.User)).Version
	return x
}

// jobGrant 平台双人补核后给本人一份以列明工作为来源的直授，每份工作各写一条链接。
func (x *formal0037) jobGrant(t *testing.T, person int64, jobs ...int64) *ent.HcmDirectGrant {
	t.Helper()
	o := x.known0037(t, person).owner
	q := directRequest(t, x.fixture, o.User, "GRANT")
	q["itemId"] = "per.roster"
	// 有效期覆盖之后推进的属地截止，停权前授权不能自然到期。
	q["until"] = time.Now().UTC().AddDate(0, 0, 10).Format(time.RFC3339)
	q["dateTo"] = time.Now().UTC().AddDate(0, 0, 8).Format(time.DateOnly)
	a := directApproval(t, x.fixture, q)
	a["independent"], a["jobs"] = false, jobs
	grantDocument(t, a)
	directCommit(t, x.fixture, q)
	db, ctx := x.db.Client, x.ctx
	row := db.HcmDirectGrant.Query().Where(gdirect.BindingID(o.Binding)).OnlyX(ctx)
	require.Equal(t, len(jobs), db.HcmPerAccessLink.Query().Where(glink.GrantRowID(row.ID), glink.Kind("DIRECT_GRANT")).CountX(ctx))
	return row
}

// ownerRight 按指定账号使用实时核权读取，禁止把另一个人的工作作为依据。
func (x *formal0037) ownerRight(t *testing.T, o data.EntryOwner, at time.Time, count int) {
	t.Helper()
	epoch := x.db.Client.HcmAccountEpoch.GetX(x.ctx, int64(o.User))
	key := scopeproof.Key{TenantID: 1, BookID: x.book.ID, UserID: o.User, MembershipID: o.Member, Epoch: epoch.Version, At: at}
	rows, err := scopeproof.Current(x.ctx, x.db.Client, key)
	require.NoError(t, err)
	require.Len(t, rows, count)
}

// accessLink 取一项授权中由指定工作提供的那条来源链接。
func (x *formal0037) accessLink(t *testing.T, grant, employment int64) *ent.HcmPerAccessLink {
	t.Helper()
	return x.db.Client.HcmPerAccessLink.Query().Where(glink.GrantRowID(grant), glink.EmploymentID(employment)).OnlyX(x.ctx)
}

// exitTask 取指定工作当前安排及对应的停权意图。
func (a *formalExit52) exitTask(t *testing.T, job int64) (*ent.HcmPerExitCurrent, *ent.HcmPerDelivery) {
	t.Helper()
	db, ctx := a.db.Client, a.ctx
	cut := db.HcmPerExitCurrent.Query().Where(c.EmploymentID(job), c.ClosedAtIsNil()).OnlyX(ctx)
	task := db.HcmPerDelivery.Query().Where(d.InstructionKey(*cut.CutKey), d.Kind("EXIT_CUT")).OnlyX(ctx)
	return cut, task
}

// runCut 以后台任务入口执行一次到期停权，与定时任务调用同一处理器。
func (a *formalExit52) runCut(t *testing.T, task *ent.HcmPerDelivery) error {
	t.Helper()
	return roles.AttemptTransaction(a.ctx, a.db.Client, func(tx *ent.Tx) error {
		_, err := directory.RunExitCut(a.ctx, tx, task)
		return err
	}).Err
}

// notRevoked 本份工作的来源、授权和账号代次都未变动。
func (x *exitCut52) notRevoked(t *testing.T) {
	t.Helper()
	db, ctx := x.db.Client, x.ctx
	require.Nil(t, x.accessLink(t, x.grant.ID, x.job.ID).EndedAt)
	require.Nil(t, db.HcmDirectGrant.GetX(ctx, x.grant.ID).RevokedAt)
	require.Equal(t, x.epoch, db.HcmAccountEpoch.GetX(ctx, int64(x.owner.User)).Version)
}

// cutDone 实际停权只发生一次：来源结束、允许撤销、账号升代一次，回执与真实时刻同源。
func (x *exitCut52) cutDone(t *testing.T, cut *ent.HcmPerExitCurrent, task *ent.HcmPerDelivery) {
	t.Helper()
	db, ctx := x.db.Client, x.ctx
	now := db.HcmPerExitCurrent.GetX(ctx, cut.ID)
	require.NotNil(t, now.CutAt)
	require.False(t, now.CutAt.Before(task.NextAt))
	done := db.HcmPerDelivery.GetX(ctx, task.ID)
	require.Equal(t, "SUCCESS", done.State)
	require.Equal(t, int32(1), done.Attempt)
	require.True(t, per.TermReference(*done.ReceiptKey))
	require.True(t, per.TermReference(*done.ReceiptRef))
	// 只撤本份工作的来源和以它为唯一依据的允许。
	link := x.accessLink(t, x.grant.ID, x.job.ID)
	require.NotNil(t, link.EndedAt)
	require.Equal(t, *now.CutAt, *link.EndedAt)
	grant := db.HcmDirectGrant.GetX(ctx, x.grant.ID)
	require.NotNil(t, grant.RevokedAt)
	require.Equal(t, fmt.Sprintf("PER-EXIT-%d", cut.RevisionID), *grant.RevokeReason)
	epoch := db.HcmAccountEpoch.GetX(ctx, int64(x.owner.User))
	require.Equal(t, x.epoch+1, epoch.Version)
	require.NotNil(t, epoch.InvalidatedAt)
}

// TestPERExitCutDue 到期前不领取，属地次日零点读取侧先阻断，到期只停一次，重复不再升代。
func TestPERExitCutDue(t *testing.T) {
	a := newExitCut52(t)
	a.issue52(t)
	cut, task := a.exitTask(t, a.job.ID)
	// 未到期时后台入口不领取。
	if err := a.runCut(t, task); !errors.Is(err, roles.ErrConflict) {
		t.Fatal("未到期被领取", err)
	}
	a.notRevoked(t)
	require.Nil(t, a.db.Client.HcmPerExitCurrent.GetX(a.ctx, cut.ID).CutAt)
	// 时间只用可注入的授权时钟推进到属地次日。
	a.choose0037(t, cut.LastDay.AddDate(0, 0, 1).Format(time.DateOnly))
	// 截止一到读取侧立即阻断，不等定时任务。
	a.ownerRight(t, a.owner, task.NextAt, 0)
	ensure(t, a.runCut(t, task))
	a.cutDone(t, cut, task)
	a.ownerRight(t, a.owner, task.NextAt, 0)
	// 重复执行不改变任何结果。
	ensure(t, a.runCut(t, task))
	a.cutDone(t, cut, task)
}

// TestPERExitCutSettle 确认前由同一处理器补做到期停权，不调用定时任务；已停权的不二次停权。
func TestPERExitCutSettle(t *testing.T) {
	a := newExitCut52(t)
	a.issue52(t)
	cut, task := a.exitTask(t, a.job.ID)
	a.grant52(t, a.account, "confirm_exit")
	q := entryAction(a.ready, "CONFIRM_EXIT")
	// 截止前没有停权回执，不能确认，也没有任何清退。
	a.checker.call(t, approvalPath+"preview", q, 409)
	a.notRevoked(t)
	require.Nil(t, a.db.Client.HcmPerExitCurrent.GetX(a.ctx, cut.ID).CutAt)
	// 只推进授权时钟：到期停权在确认的同一事务里补做。
	done := a.confirmAtCutoff(t, q)
	a.cutDone(t, cut, task)
	require.Equal(t, "CONFIRMED", a.db.Client.HcmPerExitCurrent.GetX(a.ctx, cut.ID).State)
	// 重复确认只读旧结果，后台再执行也不再停权。
	again := a.checker.call(t, approvalPath+"change", q, 200)
	require.Equal(t, done["executionVersion"], again["executionVersion"])
	ensure(t, a.runCut(t, task))
	a.cutDone(t, cut, task)
}

// confirmAtCutoff 只用授权时钟越过截止后确认，停权由确认前补做的同一处理器完成。
// 以当前有效安排的最后工作日为准：替代或恢复后的新安排不沿用原末日。
func (a *formalExit52) confirmAtCutoff(t *testing.T, q object) object {
	t.Helper()
	open := a.db.Client.HcmPerExitCurrent.Query().Where(c.ClosedAtIsNil()).OnlyX(a.ctx)
	a.choose0037(t, open.LastDay.AddDate(0, 0, 1).Format(time.DateOnly))
	return approvalConfirm(t, a.checker, q)
}

// TestPERExitCutRace 两个实例同时执行同一份到期意图，只停一次，另一个只读旧结果。
func TestPERExitCutRace(t *testing.T) {
	a := newExitCut52(t)
	a.issue52(t)
	cut, task := a.exitTask(t, a.job.ID)
	a.choose0037(t, cut.LastDay.AddDate(0, 0, 1).Format(time.DateOnly))
	// 合计只停一次，账号只升一代。
	require.Equal(t, 1, concurrentSweeps(t, a.formalExit52, task.NextAt))
	a.cutDone(t, cut, task)
}

// concurrentSweeps 两个服务实例同时各跑一轮定时入口，返回合计停权份数。
func concurrentSweeps(t *testing.T, a *formalExit52, at time.Time) int {
	t.Helper()
	counts, errs := make([]int, 2), make([]error, 2)
	var ready, done sync.WaitGroup
	// 等两个实例都就绪再同时进入，最大化重叠。
	ready.Add(2)
	done.Add(2)
	for i := range counts {
		// 每个实例在各自事务内执行，结果只以主库为准。
		go func(i int) {
			ready.Done()
			ready.Wait()
			counts[i], errs[i] = directory.RunDueExitCuts(a.ctx, a.db.Client, at)
			done.Done()
		}(i)
	}
	done.Wait()
	for _, err := range errs {
		ensure(t, err)
	}
	return counts[0] + counts[1]
}

// TestPERExitCutSweep 定时入口的每轮只处理已到期的意图，重复一轮不再停权。
func TestPERExitCutSweep(t *testing.T) {
	a := newExitCut52(t)
	a.issue52(t)
	cut, task := a.exitTask(t, a.job.ID)
	// 调度时刻未到截止的一轮不处理。
	n, err := directory.RunDueExitCuts(a.ctx, a.db.Client, task.NextAt.Add(-time.Second))
	ensure(t, err)
	require.Zero(t, n)
	a.notRevoked(t)
	// 推进授权时钟后，到期的一轮处理且只处理一次。
	a.choose0037(t, cut.LastDay.AddDate(0, 0, 1).Format(time.DateOnly))
	n, err = directory.RunDueExitCuts(a.ctx, a.db.Client, task.NextAt)
	ensure(t, err)
	require.Equal(t, 1, n)
	a.cutDone(t, cut, task)
	n, err = directory.RunDueExitCuts(a.ctx, a.db.Client, task.NextAt)
	ensure(t, err)
	require.Zero(t, n)
	a.cutDone(t, cut, task)
}

// TestPERExitCutRescheduled 改期批准后旧意图作废，过原截止也不执行，只按新截止停一次。
func TestPERExitCutRescheduled(t *testing.T) {
	a := newExitCut52(t)
	a.issue52(t)
	first, old := a.exitTask(t, a.job.ID)
	next := a.last.AddDate(0, 0, 1)
	q := entryAction(a.ready, "RESCHEDULE_EXIT")
	q["exitChange"], q["reason"] = object{"lastDay": next.Format(time.DateOnly)}, "调整最后工作日"
	sent := approvalConfirm(t, a.reader, q)
	approvalConfirm(t, a.checker, approvalAction(sent, "APPROVE"))
	cut, task := a.exitTask(t, a.job.ID)
	db := a.db.Client
	// 旧意图已取消，新意图对应新的截止代。
	require.Equal(t, "CANCELLED", db.HcmPerDelivery.GetX(a.ctx, old.ID).State)
	require.Equal(t, first.CutoffEpoch+1, cut.CutoffEpoch)
	require.NotEqual(t, old.NextAt, task.NextAt)
	// 过原截止：旧意图迟到也不执行。
	a.choose0037(t, first.LastDay.AddDate(0, 0, 1).Format(time.DateOnly))
	ensure(t, a.runCut(t, old))
	a.notRevoked(t)
	require.Nil(t, db.HcmPerExitCurrent.GetX(a.ctx, cut.ID).CutAt)
	// 新截止到达后只执行新意图。
	a.choose0037(t, next.AddDate(0, 0, 1).Format(time.DateOnly))
	ensure(t, a.runCut(t, task))
	a.cutDone(t, cut, task)
}

// TestPERExitCutCancelled 取消生效后旧意图作废，过原截止不停权，也不因旧单失去权限。
func TestPERExitCutCancelled(t *testing.T) {
	a := newExitCut52(t)
	a.issue52(t)
	cut, task := a.exitTask(t, a.job.ID)
	q := entryAction(a.ready, "CANCEL_EXIT")
	q["reason"] = "双方同意继续在岗"
	sent := approvalConfirm(t, a.reader, q)
	approvalConfirm(t, a.checker, approvalAction(sent, "APPROVE"))
	// 取消生效同时关闭安排和停权意图。
	db := a.db.Client
	closed := db.HcmPerExitCurrent.GetX(a.ctx, cut.ID)
	require.Equal(t, "CANCELLED", closed.State)
	require.NotNil(t, closed.ClosedAt)
	require.Equal(t, "CANCELLED", db.HcmPerDelivery.GetX(a.ctx, task.ID).State)
	// 过原截止：后台入口对已取消的意图只读旧结果。
	a.choose0037(t, cut.LastDay.AddDate(0, 0, 1).Format(time.DateOnly))
	ensure(t, a.runCut(t, task))
	a.notRevoked(t)
	require.Nil(t, db.HcmPerExitCurrent.GetX(a.ctx, cut.ID).CutAt)
	// 旧单已关闭，读取侧不再据此停权。
	a.ownerRight(t, a.owner, task.NextAt, 1)
}

// TestPERExitCutOtherJob 同一人跨公司两份工作共用一项授权，一份到期只撤本份，另一份到期才撤原件。
func TestPERExitCutOtherJob(t *testing.T) {
	x := startFormalWith0037(t, formalOptions0037{Extend: formalExitCatalog52})
	first := x.employ0037(t, formalApplicant0037{})
	second := x.employ0037(t, formalApplicant0037{Company: "co2", Existing: first.PersonID})
	grant := x.jobGrant(t, first.PersonID, first.ID, second.ID)
	// 授权登记后雇佣版本已推进，发起前按主库重读。
	db := x.db.Client
	first, second = db.HcmPerEmployment.GetX(x.ctx, first.ID), db.HcmPerEmployment.GetX(x.ctx, second.ID)
	a := x.prepareExit52(t, first)
	// 第二家公司另有自己的离职流程。
	x.publishExitRule52(t, "co2")
	o := x.known0037(t, first.PersonID).owner
	x.ownerRight(t, o, time.Now(), 1)
	// 第一份工作到期只撤本份来源。
	x.cutSharedJob(t, a, grant, second.ID)
	x.ownerRight(t, o, time.Now(), 1)
	// 第二份工作到期后才撤销原件，本人不再保有这项授权。
	b := &formalExit52{formal0037: x, job: second, last: second.ValidFrom.AddDate(0, 0, 1)}
	b.issue52(t)
	_, task := b.exitTask(t, second.ID)
	ensure(t, b.runCut(t, task))
	require.NotNil(t, x.accessLink(t, grant.ID, second.ID).EndedAt)
	require.NotNil(t, db.HcmDirectGrant.GetX(x.ctx, grant.ID).RevokedAt)
	x.ownerRight(t, o, task.NextAt, 0)
}

// cutSharedJob 一份工作到期时只结束本份来源，另一份来源和同一授权都保留，本人仍可使用。
func (x *formal0037) cutSharedJob(t *testing.T, a *formalExit52, grant *ent.HcmDirectGrant, other int64) {
	t.Helper()
	db := x.db.Client
	a.issue52(t)
	_, task := a.exitTask(t, a.job.ID)
	a.choose0037(t, a.last.AddDate(0, 0, 1).Format(time.DateOnly))
	ensure(t, a.runCut(t, task))
	// 本份来源已结束，另一份来源仍然开放。
	require.NotNil(t, x.accessLink(t, grant.ID, a.job.ID).EndedAt)
	require.Nil(t, x.accessLink(t, grant.ID, other).EndedAt)
	// 仍有其他有效来源，授权本身不撤销。
	require.Nil(t, db.HcmDirectGrant.GetX(x.ctx, grant.ID).RevokedAt)
	x.ownerRight(t, x.known0037(t, a.job.PersonID).owner, task.NextAt, 1)
}

// TestPERExitCutLate 过了截止才批准的离职在批准事务内立即停权，确认不必等定时任务。
func TestPERExitCutLate(t *testing.T) {
	a := newExitCut52(t)
	sent := a.sent52(t)
	// 时间只用可注入的授权时钟越过属地截止，批准本身已经逾期。
	a.choose0037(t, a.last.AddDate(0, 0, 1).Format(time.DateOnly))
	a.approved52(t, sent)
	cut, task := a.exitTask(t, a.job.ID)
	a.cutDone(t, cut, task)
	// 已有真实回执，确认不必等定时任务。
	a.grant52(t, a.account, "confirm_exit")
	done := approvalConfirm(t, a.checker, entryAction(a.ready, "CONFIRM_EXIT"))
	if done["execution"] != "APPLIED" {
		t.Fatal("逾期批准的离职未在确认后生效")
	}
}

// TestPERExitCutRollback 停权之后同一事务失败时整笔回滚，后台重试仍只停一次。
func TestPERExitCutRollback(t *testing.T) {
	a := newExitCut52(t)
	a.issue52(t)
	cut, task := a.exitTask(t, a.job.ID)
	a.choose0037(t, cut.LastDay.AddDate(0, 0, 1).Format(time.DateOnly))
	// 停权成功后同一事务再失败。
	failed := roles.AttemptTransaction(a.ctx, a.db.Client, func(tx *ent.Tx) error {
		if _, err := directory.RunExitCut(a.ctx, tx, task); err != nil {
			return err
		}
		return errors.New("合成后续失败")
	})
	if failed.Err == nil || !failed.RolledBack {
		t.Fatal("后续失败没有回滚整笔事务")
	}
	// 来源、授权、账号代次和意图都保持原样。
	a.notRevoked(t)
	db := a.db.Client
	require.Nil(t, db.HcmPerExitCurrent.GetX(a.ctx, cut.ID).CutAt)
	require.Equal(t, "PENDING", db.HcmPerDelivery.GetX(a.ctx, task.ID).State)
	// 后台重试只停一次。
	ensure(t, a.runCut(t, task))
	a.cutDone(t, cut, task)
}

// TestPERExitCutLateRollback 逾期批准的立即停权随批准整笔回滚，重试批准后仍只停一次。
func TestPERExitCutLateRollback(t *testing.T) {
	a := newExitCut52(t)
	sent := a.sent52(t)
	a.choose0037(t, a.last.AddDate(0, 0, 1).Format(time.DateOnly))
	db := a.db.Client
	// 终审建立执行发生在停权之后，让这一步失败。
	armed, fired := failExecution(db)
	armed.Store(true)
	q := pendingAction(t, a.checker, approvalAction(sent, "APPROVE"))
	a.checker.call(t, approvalPath+"change", q, 503)
	if !fired.Load() {
		t.Fatal("没有在停权之后制造失败")
	}
	// 批准、安排、意图和清退全部回滚。
	a.notRevoked(t)
	require.Zero(t, db.HcmPerExitCurrent.Query().CountX(a.ctx))
	require.Zero(t, db.HcmPerDelivery.Query().Where(d.Kind("EXIT_CUT")).CountX(a.ctx))
	// 重新批准后只停一次。
	armed.Store(false)
	a.approved52(t, sent)
	cut, task := a.exitTask(t, a.job.ID)
	a.cutDone(t, cut, task)
}

// failExecution 启用后让终审建立执行的写入失败，它只发生在逾期批准已经停权之后。
func failExecution(db *ent.Client) (*atomic.Bool, *atomic.Bool) {
	armed, fired := &atomic.Bool{}, &atomic.Bool{}
	db.HcmExecution.Use(func(next ent.Mutator) ent.Mutator {
		return ent.MutateFunc(func(ctx context.Context, m ent.Mutation) (ent.Value, error) {
			// 只在启用时拦截写入，其余办理不受影响。
			if armed.Load() && m.Op().Is(ent.OpCreate) {
				fired.Store(true)
				return nil, errors.New("合成执行失败")
			}
			return next.Mutate(ctx, m)
		})
	})
	return armed, fired
}
