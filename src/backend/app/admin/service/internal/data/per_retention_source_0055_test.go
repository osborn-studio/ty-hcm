// 核验办理方确实写入的门店定位、终止执行与退回状态。
package data

import (
	x "go-wind-admin/app/admin/service/internal/data/ent/hcmexecution"
	"testing"
	"time"
)

// TestPER0055StoreRevision 登记主体属于办理记录，首稿的作用对象是原受理门店。
func TestPER0055StoreRevision(t *testing.T) {
	f := application55(t, "DRAFT", "FILL")
	now := time.Now().UTC()
	db := f.repo.Store.DB
	rev := db.HcmPerDocket.Query().OnlyX(f.ctx).RevisionID
	db.HcmRevision.UpdateOneID(rev).SetSubjectKey("1").ExecX(f.ctx)
	f.decision55(t, now, PurgeKeep)
	db.HcmRevision.UpdateOneID(rev).SetSubjectKey("2").ExecX(f.ctx)
	f.decision55(t, now, PurgePending)
}

// TestPER0055Termination 已批准后未入职只认本份入职执行的终止，不认改错的执行方。
func TestPER0055Termination(t *testing.T) {
	f := application55(t, "APPROVED", "TERMINATED")
	end := time.Date(2026, 12, 1, 16, 0, 0, 0, time.UTC)
	db, ctx := f.repo.Store.DB, f.ctx
	rev := db.HcmPerDocket.Query().OnlyX(ctx).RevisionID
	exec := db.HcmExecution.Create().SetTenantID(1).SetBookID(2).SetRevisionID(rev).SetInitiatorBindingID(9).SetOwnerMemberID(3).
		SetInstructionKey("stop").SetExecutorKey("synthetic").SetHandlerCode("PER_ENTRY").SetEffectKey("stop").SetInputDigest(sumText([]byte("stop"))).
		SetDueAt(end).SetState("TERMINATED").SetFinishedAt(end).SetEvidenceRef("proof").SaveX(ctx)
	// 当地十二月二日正式终止，不能从前一日批准时起算。
	due := time.Date(2027, 1, 1, 16, 0, 0, 0, time.UTC)
	f.decision55(t, due.Add(-time.Nanosecond), PurgeKeep)
	f.decision55(t, due, PurgeExpired)
	exec.Update().SetHandlerCode("PER_TERM").ExecX(ctx)
	f.decision55(t, due, PurgePending)
}

// TestPER0055MissingCut 批准时尚未停权，在当地次日零点才因未确认而封闭。
func TestPER0055MissingCut(t *testing.T) {
	f := overdue55(t)
	last := time.Date(2032, 3, 31, 0, 0, 0, 0, time.UTC)
	db := f.repo.Store.DB
	f.change55(t, time.Time{})
	db.HcmPerExitCurrent.Update().ClearClosedAt().ClearCutAt().SetState("PENDING").SetLastDay(last).ExecX(f.ctx)
	db.HcmExecution.Update().Where(x.HandlerCode("PER_TERM")).SetState("READY").ClearFinishedAt().ExecX(f.ctx)
	f.boundary55(t)
}

// TestPER0055FutureEnd 工作有未来独立止日时，按左闭右开的雇佣区间核对。
func TestPER0055FutureEnd(t *testing.T) {
	f := work55(t, time.Date(2032, 3, 31, 0, 0, 0, 0, time.UTC))
	f.repo.Store.DB.HcmPerExitCurrent.Delete().ExecX(f.ctx)
	f.boundary55(t)
}

// boundary55 上海四月一日零点之前仍属原工作，过期后未确认须停读停删。
func (f *trial56) boundary55(t *testing.T) {
	at := time.Date(2032, 3, 31, 16, 0, 0, 0, time.UTC)
	f.decision55(t, at.Add(-time.Nanosecond), PurgeKeep)
	f.decision55(t, at, PurgePending)
}

// TestPER0055BrokenChain 同日更正必须有唯一接续版，不能只根据前件失去现行性而清除。
func TestPER0055BrokenChain(t *testing.T) {
	f := overdue55(t)
	old := f.day55(24, nil)
	id := f.repo.Store.DB.HcmPerRetention.Query().OnlyIDX(f.ctx)
	f.close55(t, old, f.hold(id, old.ID))
	old.Update().SetSupersededAt(time.Now()).ExecX(f.ctx)
	f.decision55(t, time.Now(), PurgePending)
	// 另一天的回执即使已关闭也不能替代这一日。
	next := f.day55(25, old)
	f.close55(t, next, f.hold(id, next.ID))
	f.decision55(t, time.Now(), PurgePending)
}
