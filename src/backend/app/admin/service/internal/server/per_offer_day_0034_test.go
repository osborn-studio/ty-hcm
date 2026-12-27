// 用真实人工草稿、已核准岗位和已核实登记重查本人所有公司的工作。
package server_test

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"

	"go-wind-admin/app/admin/service/internal/cleanup"
	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/flow"
	"go-wind-admin/app/admin/service/internal/roles"
	"go-wind-admin/pkg/entgo/viewer"
)

// TestPER0034OfferDay 同一档案的甲公司已离职、乙公司仍在职，甲公司重入按实际日期判断。
func TestPER0034OfferDay(t *testing.T) {
	a := onboardSetup(t)
	first, err := time.Parse(time.DateOnly, time.Now().UTC().Format(time.DateOnly))
	ensure(t, err)
	f, v := offer0034(t, a, first)
	p := person0034(t, a, f.subject)
	end := first.AddDate(0, 0, 1)
	offerWork0034(t, a, p, end)
	ctx := viewer.NewSystemViewerContext(t.Context())
	v.Store = data.SecretRepo{DB: f.db, Keys: keys0034(t, "OFFER")}
	// 原工作最后一天仍有重叠，失败不能留下草稿日期或排他占位。
	if err = f.verifiedOffer0034(ctx, v); !errors.Is(err, flow.ErrConflict) {
		t.Fatal("同公司重叠未拒绝", err)
	}
	assertOfferRollback(t, f)
	v.Terms.Arrangement.Start = end.Format(time.DateOnly)
	ensure(t, f.verifiedOffer0034(ctx, v))
	d := f.db.HcmPerDocket.Query().OnlyX(ctx)
	if d.PersonID == nil || *d.PersonID != p.ID || d.EffectiveOn == nil || !d.EffectiveOn.Equal(end) {
		t.Fatal("发单档案归属或实际到岗日不符")
	}
}

// TestPER0034OfferDateMismatch 人工稿已有日期时，不得用另一日安排发单。
func TestPER0034OfferDateMismatch(t *testing.T) {
	a := onboardSetup(t)
	first, err := time.Parse(time.DateOnly, time.Now().UTC().Format(time.DateOnly))
	ensure(t, err)
	f, v := offer0034(t, a, first)
	ctx := viewer.NewSystemViewerContext(t.Context())
	row := f.revision
	target := object{"revisionId": fmt.Sprint(row.ID), "revisionNo": fmt.Sprint(row.RevisionNo), "version": fmt.Sprint(row.Version)}
	a.reader.call(t, draftPath+"save", draftSave(target, "arrivalDate", first.AddDate(0, 0, 1).Format(time.DateOnly)), 200)
	f.revision = f.db.HcmRevision.GetX(ctx, row.ID)
	v.Store = data.SecretRepo{DB: f.db, Keys: keys0034(t, "OFFER")}
	if err := f.issueOffer0034(ctx, v); !errors.Is(err, flow.ErrConflict) {
		t.Fatal("草稿和用工安排日期不符仍发单", err)
	}
	assertOfferRollback(t, f)
}

// offerWork0034 原公司已核定最后工作日，另一公司的正常工作仍然有效。
func offerWork0034(t *testing.T, a *approvalEnv, p *ent.HcmPerPerson, end time.Time) {
	t.Helper()
	ctx, db := viewer.NewSystemViewerContext(t.Context()), a.db.Client
	before := db.HcmRevision.GetX(ctx, p.RevisionID)
	x := registeredExecution{takeoverSample: &takeoverSample{approvalEnv: a, before: before}}
	x.endedJob16(t, p.ID, end)
	tx, err := db.Tx(ctx)
	ensure(t, err)
	defer cleanup.Finish(tx.Rollback)
	// 用第二家公司的独立雇佣和主职保留在职事实。
	job := tx.HcmPerEmployment.Create().SetTenantID(1).SetOriginBookID(a.book.ID).SetRevisionID(p.RevisionID).SetPersonID(p.ID).
		SetEmploymentNo("parallel").SetEmployerKey("co2").SetRelationKind("full").SetRelationProof("co2-proof").
		SetLastEventID(tx.HcmEvent.Query().FirstIDX(ctx)).SetValidFrom(end.AddDate(0, -1, 0)).SaveX(ctx)
	tx.HcmPerSegment.Create().SetTenantID(1).SetOriginBookID(a.book.ID).SetRevisionID(p.RevisionID).SetEmploymentID(job.ID).
		SetValidFrom(job.ValidFrom).SetKind("PRIMARY").SetSegmentNo("parallel").SetOrgID(4001).SetWorksiteKey("S1").
		SetSiteZone(a.book.TimeZone).SetPositionKey("post1").SetShareKey("parallel").SetFte("1").SetQuotaKey("co2-quota").
		SetOccupancyKey("co2-seat").SetPayGroup("pay1").SetPayorKey("co2").SetCurrency("CNY").SetProofRef("approved").ExecX(ctx)
	ensure(t, tx.Commit())
}

// verifiedOffer0034 在真实发起命令内核实档案，复用现有发单事务。
func (f issueInput14) verifiedOffer0034(ctx context.Context, v data.ManualOffer) error {
	return roles.AttemptTransaction(ctx, f.db, func(tx *ent.Tx) error {
		if _, err := roles.LockPersonnel(ctx, tx, f.actor, roles.AccountOperation{}); err != nil {
			return err
		}
		q := f.record14(ctx, tx)
		reg, err := tx.HcmPerRegistration.UpdateOneID(q.RegistrationID).SetVerifiedRef("confirmed-person").AddVersion(1).Save(ctx)
		if err != nil {
			return err
		}
		q.RegistrationVersion = reg.Version
		_, err = v.Issue(ctx, tx, q)
		return err
	}).Err
}

// assertOfferRollback 日期、登记与在办在任一步失败时都应恢复原状。
func assertOfferRollback(t *testing.T, f issueInput14) {
	t.Helper()
	ctx := viewer.NewSystemViewerContext(t.Context())
	row := f.db.HcmRevision.GetX(ctx, f.revision.ID)
	if row.Version != f.revision.Version || string(row.Payload) != string(f.revision.Payload) ||
		f.db.HcmPerRegistration.Query().ExistX(ctx) || f.db.HcmPerExclusion.Query().ExistX(ctx) {
		t.Fatal("冲突后草稿或登记未回滚")
	}
}
