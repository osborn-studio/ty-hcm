// 按真实账套、单据及修订验证计期。只在独立 PostgreSQL 模式写合成事实。
package data

import (
	"testing"
	"time"

	"go-wind-admin/app/admin/service/internal/cleanup"
	"go-wind-admin/app/admin/service/internal/data/ent"
)

// application55 归单前的合成资料经同一套密文写入建立。
func application55(t *testing.T, state, stage string) *trial56 {
	f := fixture56(t)
	db, ctx := f.repo.Store.DB, f.ctx
	db.OrgUnit.Create().SetID(1).SetTenantID(1).SetCode("A").SetName("合成门店").ExecX(ctx)
	db.HcmBook.UpdateOneID(2).SetTimeZone("Asia/Shanghai").ExecX(ctx)
	f.seedApplication55(t, 4, state, stage)
	db.HcmPerRetention.Update().ClearDueAt().ExecX(ctx)
	return f
}

// seedApplication55 原单和修订在同一提交点校验。
func (f *trial56) seedApplication55(t *testing.T, id int64, state, stage string) {
	ctx := f.ctx
	db, err := f.repo.Store.DB.Tx(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer cleanup.Finish(db.Rollback)
	db.HcmCase.Create().SetID(id).SetTenantID(1).SetBookID(2).SetCompanyKey("synthetic").SetBusinessCode("PER").SetObjectKey(stage).SetCurrentNo(1).ExecX(ctx)
	v := revision55(db, state, id).SaveX(ctx)
	// 重开另立原单，保留根单号。
	db.HcmPerDocket.Create().SetTenantID(1).SetBookID(2).SetCaseID(id).SetRootCaseID(4).SetRevisionID(v.ID).
		SetKind("ENTRY").SetSubjectKey("subject").SetCompanyKey("synthetic").SetOrgID(1).SetOwnerMember(3).
		SetOwnerBindingID(9).SetStage(stage).SetFillMode("NONE").SetFillEpoch(1).SetAllowedFields([]byte("[]")).
		SetBasisDigest(sumText([]byte("entry"))).SetForm([]byte("{}")).ExecX(ctx)
	if err = db.Commit(); err != nil {
		t.Fatal(err)
	}
}

// revision55 退回修订具备原送审依据，日期在上海十二月一日零点。
func revision55(db *ent.Tx, state string, id int64) *ent.HcmRevisionCreate {
	end := time.Date(2026, 11, 30, 16, 0, 0, 0, time.UTC)
	v := db.HcmRevision.Create().SetTenantID(1).SetBookID(2).SetCaseID(id).SetRevisionNo(1).SetOwnerMemberID(3).
		SetOwnerBindingID(9).SetFormKey("entry").SetFormVersion("v1").SetPayload([]byte("{}")).SetSubjectKey("subject").
		SetApprovalState(state).SetUpdatedAt(end).SetDecidedAt(end)
	if state == "RETURNED" || state == "APPROVED" {
		v.SetSubmittedAt(end).SetSubmitterBindingID(9).SetAcceptNo("synthetic-entry").SetFlowRuleID(1).
			SetSnapshot([]byte("{}")).SetDecisionReason("合成核查")
	}
	return v
}

// decision55 后台先取得真实企业锁，核对逐份当前版。
func (f *trial56) decision55(t *testing.T, now time.Time, want PurgeDecision) {
	t.Helper()
	tx, err := f.repo.Store.DB.Tx(f.ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer cleanup.Finish(tx.Rollback)
	if err = lockUseJob(f.ctx, tx, 1, f.q.Ref.ID); err != nil {
		t.Fatal(err)
	}
	// 只传被锁用途的真实版本。
	rows, err := lockedUses(f.ctx, tx, 1, []int64{f.q.Ref.ID})
	if err != nil {
		t.Fatal(err)
	}
	uses, _ := purgeUses(rows)
	clock := RetentionRepo{now: func() time.Time { return now }}
	got, err := clock.Classify(f.ctx, tx, uses)
	if err != nil || len(got) != 1 || got[uses[0]] != want {
		t.Fatalf("计期结果 %v，期望 %v，错误 %v", got, want, err)
	}
}

// TestPER0055ApplicationFacts 正式取消取原件所属账套的当地日，退回不计，错主体不授权。
func TestPER0055ApplicationFacts(t *testing.T) {
	f := application55(t, "VOID", "CANCELLED")
	due := time.Date(2026, 12, 31, 16, 0, 0, 0, time.UTC)
	f.decision55(t, due.Add(-time.Nanosecond), PurgeKeep)
	f.decision55(t, due, PurgeExpired)
	// 新单另办，原单不得延期。
	f.seedApplication55(t, 5, "DRAFT", "FILL")
	f.decision55(t, due, PurgeExpired)
	f.repo.Store.DB.HcmPerRetention.Update().SetSubjectKey("other").ExecX(f.ctx)
	f.decision55(t, due, PurgePending)
}

// TestPER0055Returned 退回可继续办理，单据失联则封闭。
func TestPER0055Returned(t *testing.T) {
	f := application55(t, "RETURNED", "RETURNED")
	after := time.Date(2028, 1, 1, 0, 0, 0, 0, time.UTC)
	f.decision55(t, after, PurgeKeep)
	f.repo.Store.DB.HcmPerDocket.Delete().ExecX(f.ctx)
	f.decision55(t, after, PurgePending)
}
