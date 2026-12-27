// 在本地专库验证逐日现行跟进、待核更正、原事核看与最后一项办结。
package data

import (
	"context"
	"go-wind-admin/app/admin/service/internal/cleanup"
	"testing"
	"time"

	"go-wind-admin/app/admin/service/internal/data/ent"
)

// overdue55 固定工作日期，使用实际系统时点验证过期读。
func overdue55(t *testing.T) *trial56 {
	f := work55(t, time.Date(2025, 8, 30, 0, 0, 0, 0, time.UTC))
	f.repo.Clock = RetentionRepo{}
	f.repo.Store.Uses = RetentionRepo{}.Uses()
	return f
}

// day55 每日一条独立跟进，人工事项不伪造下游回执。
func (f *trial56) day55(day int, prior *ent.HcmPerFollowup) *ent.HcmPerFollowup {
	from := time.Date(2025, 8, day, 0, 0, 0, 0, time.UTC)
	db := f.repo.Store.DB
	rev := db.HcmPerExitCurrent.Query().OnlyX(f.ctx).RevisionID
	row := db.HcmPerFollowup.Create().SetTenantID(1).SetBookID(2).SetCaseID(6).SetRevisionID(rev).
		SetEmploymentID(31).SetSubjectKey("subject").SetCompanyKey("synthetic").SetEpisodeKey("episode").
		SetKind("SALARY").SetItemKey("salary").SetOriginLineKey("line").SetFromDay(from).SetUntilDay(from.AddDate(0, 0, 1)).
		SetEdition(1).SetRouting("MANUAL").SetStatus("PENDING").SetOwnerMember(3).SetProofRef("proof")
	// 同一天更正只能接续原明细。
	if prior != nil {
		prior.Update().SetSupersededAt(time.Now()).ExecX(f.ctx)
		row.SetPriorID(prior.ID).SetEdition(prior.Edition + 1).SetCorrectionKey("change")
	}
	return row.SaveX(f.ctx)
}

// TestPER0055HoldFacts 到期后一般读永远停止，仅原持权责任人能够从原事项核看。
func TestPER0055HoldFacts(t *testing.T) {
	f := overdue55(t)
	now := time.Now()
	id := f.repo.Store.DB.HcmPerRetention.Query().OnlyIDX(f.ctx)
	old := f.day55(24, nil)
	f.decision55(t, now, PurgePending)
	h := f.hold(id, old.ID)
	f.expectHeld55(t, old.ID, true)
	// 第一日结清，更正后新版本仍未结；第二日独立。
	f.close55(old, h)
	next := f.day55(24, old)
	second := f.day55(25, nil)
	changed := f.hold(id, next.ID)
	open := f.hold(id, second.ID)
	f.checkHolds55(t, old, next)
	f.close55(second, open)
	f.decision55(t, time.Now(), PurgePending)
	f.close55(next, changed)
	f.decision55(t, time.Now(), PurgeExpired)
	f.expectHeld55(t, next.ID, false)
	f.seal(t)
}

// close55 同一用途的其他事项不随本条结束。
func (f *trial56) close55(item *ent.HcmPerFollowup, h *ent.HcmPerHold) {
	now := time.Now()
	item.Update().SetClosedAt(now).SetStatus("CLOSED").ExecX(f.ctx)
	h.Update().SetEndedAt(now).ExecX(f.ctx)
}

// checkHolds55 封读后原事项仅能凭当前权限查阅，不可借旧版或改作他用。
func (f *trial56) checkHolds55(t *testing.T, old, next *ent.HcmPerFollowup) {
	key, err := f.repo.Seal(f.ctx, f.q.Ref)
	if err != nil || key.Epoch != 0 || !f.hasCipher() {
		t.Fatal("暂缓未保留原件", err)
	}
	denied19(t, f.ctx, f.repo.Store, f.q)
	f.expectHeld55(t, old.ID, false)
	f.expectHeld55(t, next.ID, true)
	// 仍为负责人，但授权已失效。
	saved := f.repo.Store.Authorize
	f.repo.Store.Authorize = func(context.Context, *ent.Tx, SecretRead) (string, error) { return "", errSecret }
	f.expectHeld55(t, next.ID, false)
	f.repo.Store.Authorize = saved
}

// expectHeld55 错事项及失权不能返回任何字节。
func (f *trial56) expectHeld55(t *testing.T, id int64, want bool) {
	t.Helper()
	q := f.q
	q.Purpose = "FOLLOWUP"
	body, err := f.repo.Store.ReadHeld(f.ctx, q, id)
	defer clear(body)
	if want != (err == nil) || want != (len(body) > 0) {
		t.Fatalf("原事核看期望 %v，错误 %v", want, err)
	}
}

// TestPER0055PendingChange 待核更正必须有本版对应答复才可以继续。
func TestPER0055PendingChange(t *testing.T) {
	f := overdue55(t)
	row := f.day55(24, nil)
	id := f.repo.Store.DB.HcmPerRetention.Query().OnlyIDX(f.ctx)
	f.close55(row, f.hold(id, row.ID))
	pending := f.proof55(row, "PENDING_CHANGE").SaveX(f.ctx)
	f.decision55(t, time.Now(), PurgePending)
	f.proof55(row, "CHANGE_REPLY").SetReplyTo(pending.ID).ExecX(f.ctx)
	f.decision55(t, time.Now(), PurgeExpired)
}

// proof55 合成逐日更正原凭据和回复。
func (f *trial56) proof55(row *ent.HcmPerFollowup, kind string) *ent.HcmPerEvidenceCreate {
	return f.repo.Store.DB.HcmPerEvidence.Create().SetTenantID(1).SetBookID(2).SetMemberID(3).SetBindingID(9).
		SetActorKey("synthetic").SetCommandID(3).SetRevisionID(row.RevisionID).SetEventKey(kind).SetEdition(row.Edition).
		SetBasis([]byte("{}")).SetDigest(sumText([]byte("{}"))).SetFollowupID(row.ID).SetProofKey("change").SetProofKind(kind)
}

// TestPER0055Window 交付侧在提交前后都应使用刚重算出的真实截止，不等待清扫写库。
func TestPER0055Window(t *testing.T) {
	year := time.Now().UTC().Year()
	f := work55(t, time.Date(year, 12, 23, 0, 0, 0, 0, time.UTC))
	tx, err := f.repo.Store.DB.Tx(f.ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer cleanup.Finish(tx.Rollback)
	if err = lockUseJob(f.ctx, tx, 1, f.q.Ref.ID); err != nil {
		t.Fatal(err)
	}
	due := time.Date(year+1, 6, 23, 16, 0, 0, 0, time.UTC)
	guard := RetentionRepo{now: func() time.Time { return due.Add(-time.Hour) }}.Uses()
	// 直接检查锁内读取窗口，避免依赖宿主机的当前日期。
	rows, err := guard.readable(f.ctx, tx, []SecretLink{f.q.Ref.Freeze()})
	if err != nil || len(rows) != 1 || rows[0].DueAt == nil || !rows[0].DueAt.Equal(due) {
		t.Fatal("重算截止没有带入实际读取窗口", err)
	}
	rejectStale55(t, f, tx, rows)
}

// rejectStale55 过期版号不能拿到现行结论。
func rejectStale55(t *testing.T, f *trial56, tx *ent.Tx, rows []*ent.HcmPerRetention) {
	guard := RetentionRepo{}.Uses()
	keys, _ := purgeUses(rows)
	keys[0].Version++
	if _, err := guard.Clock.Classify(f.ctx, tx, keys); err == nil {
		t.Fatal("旧版本得到结论")
	}
}
