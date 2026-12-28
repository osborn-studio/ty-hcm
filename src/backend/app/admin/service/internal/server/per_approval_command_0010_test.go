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
	a := approvalSetup(t)
	q := pendingAction(t, a.checker, approvalAction(a.submitApproval(t), "APPROVE"))
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	other := db.HcmRevision.Query().OnlyX(ctx).OwnerBindingID
	var locks, probes atomic.Int32
	db.HcmPerDocket.Intercept(countRootProbes(&probes))
	db.HcmAccountEpoch.Intercept(ent.InterceptFunc(func(next ent.Querier) ent.Querier {
		return ent.QuerierFunc(func(c context.Context, q ent.Query) (ent.Value, error) {
			// 记录前置同名检查和实际审批的取锁轮次。
			v, err := next.Query(c, q)
			rows, _ := v.([]*ent.HcmAccountEpoch)
			// 第一轮为独立的同名重查，在实际审批首次取锁时由另一连接改绑。
			if probes.Load()%2 == 1 && len(rows) >= 2 && locks.Add(1) == 2 {
				db.HcmPersonBinding.UpdateOneID(other).AddVersion(1).ExecX(ctx)
			}
			return v, err
		})
	}))
	a.checker.call(t, approvalPath+"change", q, 200)
	// 扣除同名重查的一轮，实际审批必须整笔重取且仅生成一次执行。
	if locks.Load()-1 != 2 || probes.Load()-2 != 4 || db.HcmExecution.Query().CountX(ctx) != 1 {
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
