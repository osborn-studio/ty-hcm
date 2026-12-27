// 55493 合成的正式工作从月片到逐日承接再到同一原件重签，不启动外发。
package directory

import (
	"context"
	"go-wind-admin/pkg/entgo/viewer"
	"strconv"
	"testing"
	"time"

	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/orgfacts"
	"go-wind-admin/app/admin/service/internal/perstore"
	"go-wind-admin/app/admin/service/internal/roles"
)

// signedDay65 原工作、原人、核准和业务日全部与实际工资月相同。
func signedDay65(ctx context.Context, db *ent.Client, proof string) (data.FollowupRequest, error) {
	q := data.FollowupRequest{Source: perstore.FollowupSource{TenantID: 1, Episode: "WORK.31", Kind: "PAY", Origin: "wage"},
		BookID: 8, RevisionID: 4, CaseID: 5, Company: "company", Subject: "原人", EmploymentID: 31, OwnerMember: 1, Proof: proof, Target: "paid", Zone: "Asia/Shanghai",
		Period: orgfacts.Period{From: "2027-01-18", Until: "2027-01-19"}, Actor: data.FollowupActor{Member: 1, Binding: 1, Command: 31, Key: "actor"}, At: time.Now().UTC()}
	// 只在交接事务提交后才开始领取。
	var id int64
	err := roles.AttemptTransaction(ctx, db, func(tx *ent.Tx) error {
		ids, e := data.RegisterFollowups(ctx, tx, q)
		if e == nil {
			id = ids[0]
		}
		return e
	}).Err
	if err != nil {
		return q, err
	}
	return q, confirmDay65(ctx, db, q, id)
}

// confirmDay65 通过正式领取、核实和回写建立唯一已收日指令。
func confirmDay65(ctx context.Context, db *ent.Client, q data.FollowupRequest, id int64) error {
	claim := data.DeliveryClaim{DeliveryID: data.DeliveryID{Tenant: q.Source.TenantID, Book: q.BookID, Followup: id}, At: q.At.Add(time.Second), Until: q.At.Add(time.Minute), Authorized: true, CanQuery: true, Deduplicates: true}
	var l data.DeliveryLease
	err := roles.AttemptTransaction(ctx, db, func(tx *ent.Tx) error {
		var e error
		l, e = data.ClaimDelivery(ctx, tx, claim)
		return e
	}).Err
	if err != nil {
		return err
	}
	// 领取提交后再模拟单日真实项的受控回执。
	receipt := perstore.DeliveryReceipt{Line: l.Line, Attempt: l.Attempt, Result: "CLOSED", Key: "row-65-" + strconv.FormatInt(id, 10), Ref: "signed-65-" + strconv.FormatInt(id, 10)}
	return roles.AttemptTransaction(ctx, db, func(tx *ent.Tx) error {
		_, e := data.ApplyDeliveryReceipt(ctx, tx, l, data.DeliveryAnswer{At: l.Until.Add(-time.Second), Actor: q.Actor, Authorized: true, Trusted: true, Receipt: receipt})
		return e
	}).Err
}

// TestPER0065ReissueDay 重签先确认原片和已收明细，再对照现在的工作切片。改版只报差异。
func TestPER0065ReissueDay(t *testing.T) {
	ctx, db, p := storedMonth65(t)
	month, err := p.StoredAxes(ctx, db)
	if err != nil {
		t.Fatal(err)
	}
	c := issuedMonth65(ctx, db, month)
	if err = check65(ctx, db, c, false); err != nil {
		t.Fatal(err)
	}
	q, err := signedDay65(ctx, db, c.snapshot)
	if err != nil {
		t.Fatal(err)
	}
	// 原核准引用相同，变动后的金额依据必须使重签转为差异核验。
	c.verifyDay65(t, db, q, false)
	db.HcmPerPay.UpdateOneID(9007199254740994).SetAmountID(7777).ExecX(ctx)
	c.verifyDay65(t, db, q, true)
	if db.HcmPerDelivery.Query().CountX(ctx) != 1 || db.HcmPerSliceProof.Query().CountX(ctx) != 2 {
		t.Fatal("重复发交接或覆盖原证明")
	}
}

// verifyDay65 新事务按已落原批取得后台锁，不能把前次核算结果当作本次新数据。
func (c payrollSigning) verifyDay65(t *testing.T, db *ent.Client, q data.FollowupRequest, diff bool) {
	t.Helper()
	ctx := viewer.NewSystemViewerContext(t.Context())
	err := roles.AttemptTransaction(ctx, db, func(tx *ent.Tx) error {
		if _, e := roles.LockPersonnelJob(ctx, tx, c.batch, nil); e != nil {
			return e
		}
		// 传入相同受控引用，保证本次差异来自真实切片的重验。
		result, e := c.reviewDay(ctx, tx, q, payrollRevision{month: c.months[0], proof: q.Proof})
		if e != nil {
			return e
		}
		if !result.Closed || result.Changed != diff {
			return roles.ErrConflict
		}
		return nil
	}).Err
	if err != nil {
		t.Fatal("重签核对失败", diff, err)
	}
}
