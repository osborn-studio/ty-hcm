// 已登记的离职按最后工作日查锁，按首个不在册日落事实。
package server_test

import (
	"encoding/json"
	"testing"
	"time"

	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmexecution"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperclaim"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmpereffect"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperevidence"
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
	// 确认原指令和原执行一一对应。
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
			b := a.blockExit0017(t, lock)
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
func (a *closing0017) blockExit0017(t *testing.T, lock *ent.HcmPerPeriodLock) object {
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
	if !basis.From.Equal(a.day.AddDate(0, 0, -1)) || basis.Until != nil || len(basis.Locks) != 1 || basis.Locks[0].ID != lock.ID {
		t.Fatal("离职受阻依据与实际期间或锁不符")
	}
	return blocked
}
