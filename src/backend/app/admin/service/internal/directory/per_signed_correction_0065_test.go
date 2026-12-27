// 已采用日的差异核准须与原片、旧件和更正版本同属一个工作日。
package directory

import (
	"testing"
	"time"

	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/roles"
	"go-wind-admin/pkg/entgo/viewer"
)

// approvedDay65 将已采用日和另行核准的更正留在同一次测试中。
type approvedDay65 struct {
	prior data.FollowupRequest // 已采用的原工资明细
	next  payrollCorrection    // 已审批的下一版
}

// correction65 用真实已签原批和结清回执构造同日的独立核准。
func correction65(t *testing.T) (*ent.Client, payrollSigning, approvedDay65) {
	t.Helper()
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
	// 更正凭据只能指向原来已实际采用的那一版。
	f := db.HcmPerFollowup.Query().OnlyX(ctx)
	x := payrollCorrection{now: payrollRevision{month: month, proof: "approved-next"}, actor: q.Actor, at: q.At.Add(2 * time.Minute),
		change: data.FollowupChange{Prior: f.ID, Edition: f.Edition, Version: f.Version, Key: "correction", Difference: "diff-ref"}}
	x.actor.Command++
	return db, c, approvedDay65{q, x}
}

// run65 后台按签发原批加锁，失败不能留下半份更正。
func (c payrollSigning) run65(t *testing.T, db *ent.Client, q data.FollowupRequest, x payrollCorrection) error {
	t.Helper()
	ctx := viewer.NewSystemViewerContext(t.Context())
	return roles.AttemptTransaction(ctx, db, func(tx *ent.Tx) error {
		if _, err := roles.LockPersonnelJob(ctx, tx, c.batch, nil); err != nil {
			return err
		}
		return c.correctDay(ctx, tx, q, x)
	}).Err
}

// TestPER0065SignedCorrection 版本、原件、核准或差异不符均不得新增交接。
func TestPER0065SignedCorrection(t *testing.T) {
	db, c, day := correction65(t)
	q, x := day.prior, day.next
	bad := []payrollCorrection{x, x, x, x, x}
	bad[0].change.Version++
	bad[1].change.Prior++
	bad[2].now.proof = q.Proof
	bad[3].change.Difference = ""
	bad[4].actor.Command = q.Actor.Command
	for i, v := range bad {
		if c.run65(t, db, q, v) == nil {
			t.Fatal("错误更正", i)
		}
	}
	c.confirmCorrection65(t, db, day)
}

// confirmCorrection65 正式更正只追加一次，旧件不能再次被选中。
func (c payrollSigning) confirmCorrection65(t *testing.T, db *ent.Client, day approvedDay65) {
	t.Helper()
	q, x := day.prior, day.next
	if err := c.run65(t, db, q, x); err != nil {
		t.Fatal(err)
	}
	if c.run65(t, db, q, x) == nil {
		t.Fatal("重复采用原件")
	}
	ctx := viewer.NewSystemViewerContext(t.Context())
	if db.HcmPerFollowup.Query().CountX(ctx) != 2 || db.HcmPerDelivery.Query().CountX(ctx) != 2 || db.HcmPerSliceProof.Query().CountX(ctx) != 2 {
		t.Fatal("更正覆盖原件或重复发出")
	}
}
