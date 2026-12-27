// 只写 0051～0053 的合成持久化结果，不代办审批或恢复。
package data

import (
	"testing"
	"time"

	"go-wind-admin/app/admin/service/internal/cleanup"
	"go-wind-admin/app/admin/service/internal/data/ent"
)

// work55 在真实时间线约束下建立主岗与已确认离职。
func work55(t *testing.T, last time.Time) *trial56 {
	f := application55(t, "APPROVED", "COMPLETED")
	db, ctx := f.repo.Store.DB, f.ctx
	tx, err := db.Tx(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer cleanup.Finish(tx.Rollback)
	d := tx.HcmPerDocket.Query().OnlyX(ctx)
	// 雇佣及任职同步结束，离职确认实际迟到一周。
	f.job55(tx, d.RevisionID, last)
	f.exit55(tx, last)
	tx.HcmPerDocket.UpdateOneID(d.ID).SetPersonID(11).SetEmploymentID(31).ExecX(ctx)
	tx.HcmPerRetention.Update().SetEmploymentID(31).ExecX(ctx)
	if err = tx.Commit(); err != nil {
		t.Fatal(err)
	}
	return f
}

// job55 姓名、编号及任职段须在擦除后保留。
func (f *trial56) job55(tx *ent.Tx, rev int64, last time.Time) {
	start := time.Date(2025, 1, 1, 0, 0, 0, 0, time.UTC)
	until := last.AddDate(0, 0, 1)
	tx.HcmPerPerson.Create().SetID(11).SetTenantID(1).SetOriginBookID(2).SetRevisionID(rev).SetPersonKey("subject").
		SetPersonNo("0007").SetDisplayName("合成甲").SetState("ACTIVE").SetProofRef("proof").ExecX(f.ctx)
	// 主岗覆盖整个工作期间。
	tx.HcmPerEmployment.Create().SetID(31).SetTenantID(1).SetOriginBookID(2).SetRevisionID(rev).SetEmploymentNo("job-31").
		SetPersonID(11).SetEmployerKey("synthetic").SetRelationKind("LABOR").SetRelationProof("proof").SetLastEventID(1).
		SetValidFrom(start).SetValidUntil(until).SetEpisodeKey("episode").ExecX(f.ctx)
	tx.HcmPerSegment.Create().SetTenantID(1).SetOriginBookID(2).SetRevisionID(rev).SetSegmentNo("segment").SetEmploymentID(31).
		SetKind("PRIMARY").SetOrgID(1).SetWorksiteKey("store").SetSiteZone("Asia/Shanghai").SetPositionKey("post").SetShareKey("share").
		SetFte("1").SetQuotaKey("quota").SetOccupancyKey("unit").SetPayGroup("group").SetPayorKey("synthetic").SetCurrency("CNY").
		SetProofRef("proof").SetValidFrom(start).SetValidUntil(until).ExecX(f.ctx)
}

// exit55 与 0051 一致，当前确认的截止未关闭且对应 PER_TERM 已执行。
func (f *trial56) exit55(tx *ent.Tx, last time.Time) {
	tx.HcmCase.Create().SetID(6).SetTenantID(1).SetBookID(2).SetCompanyKey("synthetic").SetBusinessCode("PER").SetObjectKey("exit").ExecX(f.ctx)
	v := revision55(tx, "APPROVED", 6).SetAcceptNo("synthetic-exit").SetFormKey("exit").SaveX(f.ctx)
	tx.HcmPerExitCurrent.Create().SetTenantID(1).SetBookID(2).SetEmploymentID(31).SetRevisionID(v.ID).SetApprovalID(v.ID).
		SetLastDay(last).SetSubmitBindingID(9).SetState("CONFIRMED").SetCutAt(last.AddDate(0, 0, 1)).SetCutKey("cut").ExecX(f.ctx)
	// 回执只用于核实结果，不得把确认日当起算日。
	tx.HcmExecution.Create().SetTenantID(1).SetBookID(2).SetRevisionID(v.ID).SetInitiatorBindingID(9).SetOwnerMemberID(3).
		SetInstructionKey("exit").SetExecutorKey("synthetic").SetHandlerCode("PER_TERM").SetEffectKey("exit").SetInputDigest(sumText([]byte("exit"))).
		SetDueAt(last).SetState("APPLIED").SetFinishedAt(last.AddDate(0, 0, 7)).SetReceiptKey("receipt").SetResultRef("result").ExecX(f.ctx)
}

// TestPER0055WorkFacts 未确认先封闭，延后重算，撤销不再清除本工作。
func TestPER0055WorkFacts(t *testing.T) {
	last := time.Date(2026, 12, 23, 0, 0, 0, 0, time.UTC)
	due := time.Date(2027, 6, 23, 16, 0, 0, 0, time.UTC)
	f := work55(t, last)
	f.decision55(t, due.Add(-time.Nanosecond), PurgeKeep)
	f.decision55(t, due, PurgeExpired)
	// 状态冲突时暂缓，等更正事实完整才采用新日。
	f.repo.Store.DB.HcmPerExitCurrent.Update().SetState("PENDING").ExecX(f.ctx)
	f.decision55(t, due, PurgePending)
	f.change55(t, last.AddDate(0, 0, 2))
	f.decision55(t, due, PurgeKeep)
	f.decision55(t, due.AddDate(0, 0, 2), PurgeExpired)
	f.change55(t, time.Time{})
	f.decision55(t, due.AddDate(1, 0, 0), PurgeKeep)
}

// change55 同事务模拟延后或撤销已落库的合成结果。
func (f *trial56) change55(t *testing.T, last time.Time) {
	tx, err := f.repo.Store.DB.Tx(f.ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer cleanup.Finish(tx.Rollback)
	ctx := f.ctx
	if last.IsZero() {
		tx.HcmPerEmployment.Update().ClearValidUntil().ExecX(ctx)
		tx.HcmPerSegment.Update().ClearValidUntil().ExecX(ctx)
		tx.HcmPerExitCurrent.Update().SetState("CANCELLED").SetClosedAt(time.Now()).ExecX(ctx)
	} else {
		// 只补历史时主岗和雇佣同时延后。
		tx.HcmPerEmployment.Update().SetValidUntil(last.AddDate(0, 0, 1)).ExecX(ctx)
		tx.HcmPerSegment.Update().SetValidUntil(last.AddDate(0, 0, 1)).ExecX(ctx)
		tx.HcmPerExitCurrent.Update().SetState("CONFIRMED").SetLastDay(last).ExecX(ctx)
	}
	if err = tx.Commit(); err != nil {
		t.Fatal(err)
	}
}

// TestPER0055MonthEnd 八月三十日离职从三十一日起算，二月不足保留至月底。
func TestPER0055MonthEnd(t *testing.T) {
	f := work55(t, time.Date(2026, 8, 30, 0, 0, 0, 0, time.UTC))
	due := time.Date(2027, 2, 28, 16, 0, 0, 0, time.UTC)
	f.decision55(t, due.Add(-time.Nanosecond), PurgeKeep)
	f.decision55(t, due, PurgeExpired)
}
