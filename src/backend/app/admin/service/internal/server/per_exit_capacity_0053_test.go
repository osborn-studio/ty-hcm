// 已退原编制不能代替当前核准额度或挤占实际需要的单位。
package server_test

import (
	"testing"
	"time"

	"go-wind-admin/app/admin/service/internal/cleanup"
	"go-wind-admin/app/admin/service/internal/data/ent"
	p "go-wind-admin/app/admin/service/internal/data/ent/hcmperpolicy"
	"go-wind-admin/pkg/entgo/viewer"
)

// TestPER0053MissingQuota 原批准覆盖到岗但不覆盖应补期间，不能凭旧实占反推可用额度。
func TestPER0053MissingQuota(t *testing.T) {
	a, done := restoredEnv53(t, 0)
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	sent := approvalConfirm(t, a.reader, correction53(done, ""))
	old := pendingAction(t, a.checker, approvalAction(sent, "APPROVE"))
	db.HcmPerPolicy.Update().Where(p.PolicyKey("occ1")).SetValidUntil(a.day.AddDate(0, 0, 3)).AddVersion(1).ExecX(ctx)
	a.checker.call(t, approvalPath+"preview", approvalAction(sent, "APPROVE"), 409)
	a.checker.call(t, approvalPath+"change", old, 409)
	if db.HcmPerEmployment.Query().OnlyX(ctx).ExitRef == nil || db.HcmPerSeat.Query().CountX(ctx) != 1 {
		t.Fatal("缺额仍恢复工作或重复扣额")
	}
}

// TestPER0053ReservedLater 他人只预留未来的一段，也不能恢复成持续占用。
func TestPER0053ReservedLater(t *testing.T) {
	a, done := restoredEnv53(t, 0)
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	old := db.HcmPerSeat.Query().OnlyX(ctx)
	otherSeat53(db, old, a.day.AddDate(0, 0, 5)).SetValidUntil(a.day.AddDate(0, 0, 7)).SetState("HELD").ExecX(ctx)
	a.reader.call(t, approvalPath+"preview", correction53(done, ""), 409)
}

// otherSeat53 不同工作只共用同一额度及单位。
func otherSeat53(db *ent.Client, old *ent.HcmPerSeat, from time.Time) *ent.HcmPerSeatCreate {
	return db.HcmPerSeat.Create().SetTenantID(old.TenantID).SetOriginBookID(old.OriginBookID).SetRevisionID(old.RevisionID).
		SetValidFrom(from).SetSegmentNo("other-work").SetQuotaKey(old.QuotaKey).SetUnitKey(old.UnitKey).SetOccupancyKey("other-use").
		SetShareKey("other-share").SetAmount(old.Amount).SetSliceNo(1)
}

// TestPER0053Occupied 他人在原截止后已实占，不能挤占其单位。
func TestPER0053Occupied(t *testing.T) {
	a, done := restoredEnv53(t, 0)
	a.workAfterExit53(t, false)
	a.reader.call(t, approvalPath+"preview", correction53(done, ""), 409)
}

// TestPER0053Rehired 本人同公司已另立工作，即使原岗位未被占也不能恢复。
func TestPER0053Rehired(t *testing.T) {
	a, done := restoredEnv53(t, 0)
	a.workAfterExit53(t, true)
	a.reader.call(t, approvalPath+"preview", correction53(done, ""), 409)
}

// workAfterExit53 在实际原工作结束后另建雇佣和连续主岗。
func (a *closing0017) workAfterExit53(t *testing.T, same bool) {
	ctx := viewer.NewSystemViewerContext(t.Context())
	tx, err := a.db.Client.Tx(ctx)
	ensure(t, err)
	defer cleanup.Finish(tx.Rollback)
	db := tx.Client()
	old := db.HcmPerSeat.Query().OnlyX(ctx)
	id := db.HcmPerPerson.Query().OnlyIDX(ctx)
	quota := old.QuotaKey
	if !same {
		id = db.HcmPerPerson.Create().SetTenantID(1).SetOriginBookID(1).SetRevisionID(a.row.ID).SetPersonKey("other-worker").
			SetPersonNo("other01").SetDisplayName("同岗同事").SetProofRef("verified").SetState("ACTIVE").SaveX(ctx).ID
	} else {
		quota = "another-quota"
	}
	// 工作不从原岗继承任何释放依据。
	job := db.HcmPerEmployment.Create().SetTenantID(1).SetOriginBookID(1).SetRevisionID(a.row.ID).SetPersonID(id).SetEmploymentNo("other-work").
		SetEmployerKey("co1").SetRelationKind("full").SetRelationProof("employment").SetLastEventID(tx.HcmEvent.Query().FirstIDX(ctx)).SetValidFrom(a.day).SaveX(ctx)
	a.newPrimary53(t, db, job, quota)
	ensure(t, tx.Commit())
}

// newPrimary53 另立的主岗和实占同事务生效。
func (a *closing0017) newPrimary53(t *testing.T, db *ent.Client, job *ent.HcmPerEmployment, quota string) {
	ctx := viewer.NewSystemViewerContext(t.Context())
	old := db.HcmPerSeat.Query().OnlyX(ctx)
	seg := db.HcmPerSegment.Create().SetTenantID(1).SetOriginBookID(1).SetRevisionID(old.RevisionID).SetEmploymentID(job.ID).
		SetValidFrom(job.ValidFrom).SetKind("PRIMARY").SetSegmentNo("other-work").SetOrgID(4001).
		SetWorksiteKey("S1").SetSiteZone(a.book.TimeZone).SetPositionKey("post1").SetShareKey("other-share").SetFte("1").
		SetQuotaKey(quota).SetOccupancyKey("other-use").SetPayGroup("pay1").SetPayorKey("co1").SetCurrency("CNY").SetProofRef("approved").SaveX(ctx)
	otherSeat53(db, old, a.day).SetQuotaKey(quota).SetSegmentID(seg.ID).SetState("USED").ExecX(ctx)
}
