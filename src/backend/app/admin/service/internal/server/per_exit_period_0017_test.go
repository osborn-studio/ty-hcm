// 已登记的离职按最后工作日查锁，按首个不在册日落事实。
package server_test

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmexecution"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperclaim"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmpereffect"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperevidence"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperpolicy"
	"go-wind-admin/app/admin/service/internal/perstore"
	"go-wind-admin/pkg/entgo/viewer"
)

// TestPER0017ExitDispatch 无锁和紧邻末日之前的单日锁均不妨碍派发。
func TestPER0017ExitDispatch(t *testing.T) {
	t.Run("Unlocked", func(t *testing.T) {
		a := exit0017(t)
		a.dispatchExit0017(t, a.ready)
	})
	// day 是首个不在册日，前推两天为最后工作日的前一天。
	t.Run("BeforeLast", func(t *testing.T) {
		a := exit0017(t)
		a.lockBusiness(t, "EXIT", a.day.AddDate(0, 0, -2))
		a.dispatchExit0017(t, a.ready)
	})
}

// exitReady0017 核对实际核准件、首代指令和待执行状态，恢复不得改期或自动投递。
func (a *closing0017) exitReady0017(t *testing.T) {
	t.Helper()
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	r := db.HcmRevision.GetX(ctx, a.row.ID)
	var payload struct {
		Term perstore.TermProof // 冻结的离职依据。
	}
	ensure(t, json.Unmarshal(r.Payload, &payload))
	p := payload.Term
	if r.FormKey != "exit" || r.ApprovalState != "APPROVED" || p.Axis != "EXIT" || p.Job != a.job || p.Last != a.day.AddDate(0, 0, -1).Format(time.DateOnly) || p.Day != a.day.Format(time.DateOnly) {
		t.Fatal("原单未按最后工作日及其下一日冻结")
	}
	a.checkExitInstruction0017(t, r)
}

// checkExitInstruction0017 确认原指令和原执行一一对应，且都沿用冻结生效日。
func (a *closing0017) checkExitInstruction0017(t *testing.T, r *ent.HcmRevision) {
	t.Helper()
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	e := db.HcmExecution.Query().Where(hcmexecution.RevisionID(r.ID)).OnlyX(ctx)
	i := db.HcmPerInstruction.Query().OnlyX(ctx)
	if e.State != "READY" || e.AttemptNo != 0 || i.ExecutionID != e.ID || i.Generation != 1 || i.CurrentBlockID != nil || i.SealedAt != nil ||
		r.BusinessDate == nil || !r.BusinessDate.Equal(a.day) || !i.EffectiveDay.Equal(a.day) || !i.DueAt.Equal(e.DueAt) {
		t.Fatal("首个不在册日与指令不一致或已经提前派发")
	}
}

// dispatchExit0017 同一确认重试只能回读，另行派发不得再产生事实。
func (a *closing0017) dispatchExit0017(t *testing.T, ready object) {
	t.Helper()
	a.exitReady0017(t)
	q := entryAction(ready, "DISPATCH")
	got := approvalConfirm(t, a.officer, q)
	again := a.officer.call(t, approvalPath+"change", q, 200)
	if got["execution"] != "APPLIED" || again["execution"] != "APPLIED" || got["executionVersion"] != again["executionVersion"] {
		t.Fatal("离职未生效或重投生成了新版本", got["execution"], again["execution"])
	}
	// 使用最新版本重新派发也应被拒绝。
	a.officer.call(t, approvalPath+"preview", entryAction(got, "DISPATCH"), 409)
	a.exitApplied0017(t)
}

// exitApplied0017 对照工作截止、交接、来源、执行回执和唯一采用结果。
func (a *closing0017) exitApplied0017(t *testing.T) {
	t.Helper()
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	job := db.HcmPerEmployment.Query().OnlyX(ctx)
	seat := db.HcmPerSeat.Query().OnlyX(ctx)
	if job.ExitRef == nil || job.ValidUntil == nil || !job.ValidUntil.Equal(a.day) || seat.State != "RELEASED" ||
		seat.ValidUntil == nil || !seat.ValidUntil.Equal(a.day) || db.HcmPerHandoff.Query().CountX(ctx) != len(exitList()) {
		t.Fatal("原雇佣或占用未按首个不在册日截止，或交接数有误")
	}
	// 上一日的入职另有执行，只查本次离职。
	e := db.HcmExecution.Query().Where(hcmexecution.RevisionID(a.row.ID)).OnlyX(ctx)
	i := db.HcmPerInstruction.Query().OnlyX(ctx)
	result := db.HcmPerEffect.Query().Where(hcmpereffect.RevisionID(a.row.ID)).OnlyX(ctx)
	claim := db.HcmPerClaim.Query().Where(hcmperclaim.RevisionID(a.row.ID)).OnlyX(ctx)
	if e.State != "APPLIED" || e.AttemptNo != 1 || e.ReceiptKey == nil || i.SealedAt == nil || i.CurrentBlockID != nil ||
		i.ExecutionID != e.ID || result.ExecutionID != e.ID || claim.State != "APPLIED" {
		t.Fatal("离职未按原指令唯一执行并封代")
	}
}

// TestPER0017ExitLocks 末日及以后至开放上界都要查锁，撤锁后恢复原日再单独确认。
func TestPER0017ExitLocks(t *testing.T) {
	for name, offset := range map[string]int{"LastDay": -1, "FirstAbsent": 0, "Later": 93} {
		t.Run(name, func(t *testing.T) {
			a := exit0017(t)
			lock := a.lockBusiness(t, "EXIT", a.day.AddDate(0, 0, offset))
			b := a.blockExit0017(t, lock, nil)
			// 原锁仍在不得恢复或通用终止。
			a.officer.call(t, approvalPath+"preview", entryAction(b, "RESTORE"), 409)
			a.officer.call(t, approvalPath+"preview", endRequest(b), 403)
			db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
			db.HcmPerPeriodLock.UpdateOne(lock).SetRevokedAt(time.Now().UTC()).AddVersion(1).ExecX(ctx)
			ready := approvalConfirm(t, a.officer, entryAction(b, "RESTORE"))
			a.dispatchExit0017(t, ready)
		})
	}
}

// blockExit0017 先验证真实派发被阻挡，再从受阻证据核对所查期间和锁。
func (a *closing0017) blockExit0017(t *testing.T, lock *ent.HcmPerPeriodLock, until *time.Time) object {
	t.Helper()
	a.officer.call(t, approvalPath+"preview", entryAction(a.ready, "DISPATCH"), 409)
	blocked := approvalConfirm(t, a.officer, entryAction(a.ready, "BLOCK"))
	a.blocked(t, blocked)
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	ev := db.HcmPerEvidence.Query().Where(hcmperevidence.EventKeyHasPrefix("BLOCK-")).OnlyX(ctx)
	var basis struct {
		From  time.Time            // 离职末日。
		Until *time.Time           // 雇佣原排他止日。
		Locks []struct{ ID int64 } // 交集中的锁。
	}
	ensure(t, json.Unmarshal(ev.Basis, &basis))
	// 日期证据须覆盖末日，且不能把首个不在册日当作开放雇佣的上界。
	if !basis.From.Equal(a.day.AddDate(0, 0, -1)) || (basis.Until != nil) != (until != nil) || until != nil && !basis.Until.Equal(*until) ||
		len(basis.Locks) != 1 || basis.Locks[0].ID != lock.ID {
		t.Fatal("离职受阻依据与实际期间或锁不符")
	}
	return blocked
}

// TestPER0017ExitOriginalEnd 固定期限雇佣查到原末日，止日之后的锁不妨碍提前离职。
func TestPER0017ExitOriginalEnd(t *testing.T) {
	checkExitOriginalEnd0017(t, 7)
}

// TestPER0017ExitEndAtCutoff 原雇佣刚好在首个不在册日到期，只有最后工作日仍在核锁范围。
func TestPER0017ExitEndAtCutoff(t *testing.T) {
	checkExitOriginalEnd0017(t, 0)
}

// checkExitOriginalEnd0017 提前离职与原期届满适用相同的排他止日。
func checkExitOriginalEnd0017(t *testing.T, days int) {
	t.Helper()
	t.Run("AfterEnd", func(t *testing.T) {
		a, until := boundedExit0017(t, days)
		a.lockBusiness(t, "EXIT", until)
		a.dispatchExit0017(t, a.ready)
	})
	// 同时放置两把锁，受阻只能引用原雇佣最后一天的锁。
	t.Run("AtEnd", func(t *testing.T) {
		a, until := boundedExit0017(t, days)
		a.lockBusiness(t, "EXIT", until)
		lock := a.lockBusiness(t, "EXIT", until.AddDate(0, 0, -1))
		a.blockExit0017(t, lock, &until)
	})
}

// TestPER0017ExitDependency 原复核资料过期时，仍按原雇佣范围重记受阻，不能恢复或终止。
func TestPER0017ExitDependency(t *testing.T) {
	a, until := boundedExit0017(t, 7)
	lock := a.lockBusiness(t, "EXIT", a.day)
	blocked := a.blockExit0017(t, lock, &until)
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	// 锁解除后，原雇佣期限外仍有另一把锁，且原单的期间复核资料已到期。
	db.HcmPerPeriodLock.UpdateOne(lock).SetRevokedAt(time.Now().UTC()).AddVersion(1).ExecX(ctx)
	a.lockBusiness(t, "EXIT", until)
	db.HcmPerPolicy.Update().Where(hcmperpolicy.PolicyKey("term-period-" + a.job)).SetValidUntil(a.day).ExecX(ctx)
	again := a.requireReblock(t, blocked, "PER_DEPENDENCY")
	// 只能留痕待补证，不得用残缺依据恢复、重记相同阻碍或通用终止。
	a.officer.call(t, approvalPath+"preview", entryAction(again, "RESTORE"), 409)
	a.officer.call(t, approvalPath+"preview", entryAction(again, "BLOCK"), 409)
	a.officer.call(t, approvalPath+"preview", endRequest(again), 403)
}

// boundedExit0017 按与首个不在册日相隔的天数建立原雇佣、主职和实占的共同止日。
func boundedExit0017(t *testing.T, days int) (*closing0017, time.Time) {
	t.Helper()
	a := prepareTermCatalog(t, exitClosingItems)
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	until := a.day.AddDate(0, 0, days)
	db.Use(fixedEnd0017(until))
	a.priorJob(t)
	job := db.HcmPerEmployment.Query().OnlyX(ctx)
	if job.ValidUntil == nil || !job.ValidUntil.Equal(until) || job.ExitRef != nil {
		t.Fatal("样本缺少原雇佣止日或已离职")
	}
	return approvedExit0017(t, a), until
}

// fixedEnd0017 仅在合成入职创建雇佣、主职和转为实占时写入原期限，保留全部数据库约束。
func fixedEnd0017(until time.Time) ent.Hook {
	return func(next ent.Mutator) ent.Mutator {
		return ent.MutateFunc(func(ctx context.Context, m ent.Mutation) (ent.Value, error) {
			// 预占转实时设置一次，离职释放时不再干预。
			if v, ok := m.(*ent.HcmPerSeatMutation); ok {
				if state, _ := v.State(); state == "USED" {
					v.SetValidUntil(until)
				}
			} else if m.Op().Is(ent.OpCreate) {
				// 仅构造入职时的原雇佣和同期间主职。
				switch v := m.(type) {
				case *ent.HcmPerEmploymentMutation:
					v.SetValidUntil(until)
				case *ent.HcmPerSegmentMutation:
					v.SetValidUntil(until)
				}
			}
			return next.Mutate(ctx, m)
		})
	}
}
