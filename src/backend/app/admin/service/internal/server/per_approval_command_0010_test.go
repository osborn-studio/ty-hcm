// 经实际审批入口验证企业命令域、多主体锁和回执失联。
package server_test

import (
	"context"
	"fmt"
	"strings"
	"sync/atomic"
	"testing"

	entgo "entgo.io/ent"
	"entgo.io/ent/dialect/sql"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmcommand"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmevent"
	"go-wind-admin/pkg/entgo/viewer"
)

// TestPER0010ApprovalLost 真实提交后丢失驱动回执，只重读原审批结果，不另立执行指令。
func TestPER0010ApprovalLost(t *testing.T) {
	a := approvalSetup(t)
	q := pendingAction(t, a.checker, approvalAction(a.submitApproval(t), "APPROVE"))
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	var commits atomic.Int32
	injectPER0010Commit(db, lostPER0010Receipt(&commits))
	out := a.checker.call(t, approvalPath+"change", q, 200)
	c := db.HcmCommand.Query().Where(hcmcommand.RequestKey(q["requestId"].(string))).OnlyX(ctx)
	e := db.HcmEvent.Query().Where(hcmevent.CommandID(c.ID)).OnlyX(ctx)
	// 只接受命中人事专用唯一域的受理记录。
	if out["state"] != "APPROVED" || c.ActionCode != "PER_APPROVE" || e.EventCode != c.ActionCode || commits.Load() != 1 {
		t.Fatalf("批准未按人事命令域回读 %s %s %d", c.ActionCode, e.EventCode, commits.Load())
	}
	if db.HcmExecution.Query().CountX(ctx) != 1 || db.HcmPerClaim.Query().OnlyX(ctx).State != "OPEN" {
		t.Fatal("失联重复派发或改变来源")
	}
}

// TestPER0010ApprovalLocks 先按账号锁原提交人和批准人，再取企业、原单、修订、在办和任务。
func TestPER0010ApprovalLocks(t *testing.T) {
	a := approvalSetup(t)
	q := pendingAction(t, a.checker, approvalAction(a.submitApproval(t), "APPROVE"))
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	var checked atomic.Bool
	db.HcmCase.Use(func(next ent.Mutator) ent.Mutator {
		return ent.MutateFunc(func(c context.Context, mu ent.Mutation) (ent.Value, error) {
			// 用另一连接跳过已锁记录，避免同一事务观察自己的锁。
			checked.Store(approvalLocked0010(ctx, db))
			return next.Mutate(c, mu)
		})
	})
	a.checker.call(t, approvalPath+"change", q, 200)
	if !checked.Load() {
		t.Fatal("批准写入前没有按序锁齐依赖")
	}
}

// approvalLocked0010 不以查询不到业务行冒充取锁成功。
func approvalLocked0010(ctx context.Context, db *ent.Client) bool {
	skip := sql.WithLockAction(sql.SkipLocked)
	accounts := db.HcmAccountEpoch.Query().CountX(ctx)
	open := db.HcmAccountEpoch.Query().ForUpdate(skip).AllX(ctx)
	if accounts-len(open) < 2 || db.HcmTask.Query().CountX(ctx) != 1 || db.HcmPerClaim.Query().CountX(ctx) != 1 {
		return false
	}
	return len(db.HcmCase.Query().ForUpdate(skip).AllX(ctx)) == 0 &&
		len(db.HcmRevision.Query().ForUpdate(skip).AllX(ctx)) == 0 &&
		len(db.HcmTask.Query().ForUpdate(skip).AllX(ctx)) == 0 &&
		len(db.HcmPerClaim.Query().ForUpdate(skip).AllX(ctx)) == 0
}

// TestPER0010DelegatedCommand 代理批准命令必须指向当次生效的委托依据，重放不换委托。
func TestPER0010DelegatedCommand(t *testing.T) {
	a := approvalSetup(t)
	agent := a.approvalAgent(t, "approve", "recover", "exception_return")
	d := a.approveDelegate(t, "a")
	q := pendingAction(t, agent, approvalAction(a.submitApproval(t), "APPROVE"))
	agent.call(t, approvalPath+"change", q, 200)
	agent.call(t, approvalPath+"change", q, 200)
	// 受理主体至少包含实际绑定、受托依据及原委托绑定。
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	c := db.HcmCommand.Query().Where(hcmcommand.RequestKey(q["requestId"].(string))).OnlyX(ctx)
	if !strings.HasSuffix(c.ActorKey, fmt.Sprintf(":b:%d:d:%d:p:%d", d.DelegateBindingID, d.ID, d.PrincipalBindingID)) || c.ActionCode != "PER_APPROVE" {
		t.Fatal("未将实际委托纳入人事受理身份")
	}
	expireWorkDelegation(t, d, false)
	agent.call(t, approvalPath+"change", q, 403)
}

// TestPER0010ExecutionLost 点击确认的命令与审批采用同一主库回查保护。
func TestPER0010ExecutionLost(t *testing.T) {
	a := approvalSetup(t)
	q := pendingAction(t, a.reader, entryAction(executionReady(t, a), "DISPATCH"))
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	var commits atomic.Int32
	injectPER0010Commit(db, lostPER0010Receipt(&commits))
	out := a.reader.call(t, approvalPath+"change", q, 200)
	c := db.HcmCommand.Query().Where(hcmcommand.RequestKey(q["requestId"].(string))).OnlyX(ctx)
	if out["execution"] != "BLOCKED" || c.ActionCode != "PER_DISPATCH" || commits.Load() != 1 || db.HcmExecution.Query().OnlyX(ctx).Version != 2 {
		t.Fatal("确认失联未受控回读原指令")
	}
}

// TestPER0010PriorApproval 模拟升级前已经存在的原命令，切换受理域不能影响有权回查。
func TestPER0010PriorApproval(t *testing.T) {
	a := approvalSetup(t)
	q := pendingAction(t, a.checker, approvalAction(a.submitApproval(t), "APPROVE"))
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	db.HcmCommand.Use(func(next ent.Mutator) ent.Mutator {
		return ent.MutateFunc(func(c context.Context, mu ent.Mutation) (ent.Value, error) {
			m := mu.(*ent.HcmCommandMutation)
			if action, _ := m.ActionCode(); action == "PER_APPROVE" {
				m.SetActionCode("WF_PER_APPROVE")
			}
			return next.Mutate(c, mu)
		})
	})
	// 原号重放只读旧回执，内容变化仍然冲突。
	a.checker.call(t, approvalPath+"change", q, 200)
	a.checker.call(t, approvalPath+"change", q, 200)
	q["proof"] = strings.Repeat("a", 64)
	a.checker.call(t, approvalPath+"change", q, 409)
	if db.HcmCommand.Query().Where(hcmcommand.RequestKey(q["requestId"].(string))).CountX(ctx) != 1 ||
		db.HcmExecution.Query().CountX(ctx) != 1 {
		t.Fatal("旧受理跨域重复采用")
	}
}

// TestPER0010RelatedRebind 账号集合相同但另一方绑定版本已经变化，也须退回重取，不能只复核当前人。
func TestPER0010RelatedRebind(t *testing.T) {
	t.Run("同名预查", func(t *testing.T) { relatedRebind0010(t, 1) })
	t.Run("批准写入", func(t *testing.T) { relatedRebind0010(t, 2) })
}

// relatedRebind0010 两笔独立事务分别注入一次改绑，只有命中的事务须整笔重取。
func relatedRebind0010(t *testing.T, changeAt int32) {
	t.Helper()
	a := approvalSetup(t)
	q := pendingAction(t, a.checker, approvalAction(a.submitApproval(t), "APPROVE"))
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	other := db.HcmRevision.Query().OnlyX(ctx).OwnerBindingID
	var locks, probes atomic.Int32
	db.HcmPerDocket.Intercept(countRootProbes(&probes))
	before := db.HcmPersonBinding.GetX(ctx, other).Version
	db.HcmAccountEpoch.Intercept(rebindDuringLock0010(&probes, &locks, changeAt, func() {
		db.HcmPersonBinding.UpdateOneID(other).AddVersion(1).ExecX(ctx)
	}))
	// 同名预查与批准各一次，改绑只触发一次额外重取，每次均有前后两次查根。
	a.checker.call(t, approvalPath+"change", q, 200)
	if db.HcmPersonBinding.GetX(ctx, other).Version != before+1 || locks.Load() != 3 || probes.Load() != 6 || db.HcmExecution.Query().CountX(ctx) != 1 {
		t.Fatalf("关联改绑后取锁次数为 %d，查根次数为 %d", locks.Load(), probes.Load())
	}
}

// countRootProbes 只统计前后两次查根，排除后续锁定和原审批读单。
func countRootProbes(probes *atomic.Int32) ent.Interceptor {
	return ent.InterceptFunc(func(next ent.Querier) ent.Querier {
		return ent.QuerierFunc(func(c context.Context, q ent.Query) (ent.Value, error) {
			if entgo.QueryFromContext(c).Op == entgo.OpQueryOnly {
				probes.Add(1)
			}
			return next.Query(c, q)
		})
	})
}

// rebindDuringLock0010 只在指定事务已查根且写锁已取时，从另一连接改变绑定版本。
func rebindDuringLock0010(probes, locks *atomic.Int32, changeAt int32, change func()) ent.Interceptor {
	return ent.InterceptFunc(func(next ent.Querier) ent.Querier {
		return ent.QuerierFunc(func(c context.Context, q ent.Query) (ent.Value, error) {
			v, err := next.Query(c, q)
			rows, _ := v.([]*ent.HcmAccountEpoch)
			// 排除读取候选人时的团队账号查询。
			if probes.Load()%2 == 1 && len(rows) >= 2 && locks.Add(1) == changeAt {
				change()
			}
			return v, err
		})
	})
}
