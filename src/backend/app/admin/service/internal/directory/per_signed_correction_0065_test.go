// 已采用日的差异核准须与原片、旧件和更正版本同属一个工作日。
package directory

import (
	"testing"
	"time"

	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/data/ent"
	follow "go-wind-admin/app/admin/service/internal/data/ent/hcmperfollowup"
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
	ctx := viewer.NewSystemViewerContext(t.Context())
	// 同一更正凭据即使换命令也只回读首笔。
	id := db.HcmPerFollowup.Query().Where(follow.Edition(2)).OnlyIDX(ctx)
	if err := c.run65(t, db, q, x); err != nil {
		t.Fatal("同命令回读失败", err)
	}
	x.actor.Command++
	if err := c.run65(t, db, q, x); err != nil || id != db.HcmPerFollowup.Query().Where(follow.Edition(2)).OnlyIDX(ctx) {
		t.Fatal("另命令没有回读原件", err)
	}
	if db.HcmPerFollowup.Query().CountX(ctx) != 2 || db.HcmPerDelivery.Query().CountX(ctx) != 2 || db.HcmPerSliceProof.Query().CountX(ctx) != 2 {
		t.Fatal("更正覆盖原件或重复发出")
	}
}

// TestPER0065NextCorrection 第一笔更正有独立结清回执后才能再核准同一日的第二笔。
func TestPER0065NextCorrection(t *testing.T) {
	db, c, day := correction65(t)
	q, x := day.prior, day.next
	if err := c.run65(t, db, q, x); err != nil {
		t.Fatal(err)
	}
	// 以实际采用的第二版作为新的请求前件，稳定来源仍沿用首版。
	ctx := viewer.NewSystemViewerContext(t.Context())
	q.Actor, q.At, q.Proof, q.Change = x.actor, x.at, x.now.proof, &day.next.change
	f := db.HcmPerFollowup.Query().Where(follow.Edition(2)).OnlyX(ctx)
	if err := confirmDay65(ctx, db, q, f.ID); err != nil {
		t.Fatal(err)
	}
	// 已确认的前件版本由库内真实结清操作给出。
	f = db.HcmPerFollowup.GetX(ctx, f.ID)
	x.actor.Command++
	x.at, x.now.proof = q.At.Add(2*time.Minute), "approved-third"
	x.change = data.FollowupChange{Prior: f.ID, Edition: f.Edition, Version: f.Version, Key: "correction-2", Difference: "diff-2"}
	c.checkNext65(t, db, q, x)
	c.checkReplay65(t, db, day)
}

// checkNext65 错签发批次不得借用已结清前件，正确签发件的两条前件链均应连续。
func (c payrollSigning) checkNext65(t *testing.T, db *ent.Client, q data.FollowupRequest, x payrollCorrection) {
	t.Helper()
	ctx := viewer.NewSystemViewerContext(t.Context())
	bad := q
	bad.Proof = c.snapshot
	if c.run65(t, db, bad, x) == nil {
		t.Fatal("首版依据冒用第二版")
	}
	// 第二次更正沿最新已确认交接追加。
	if err := c.run65(t, db, q, x); err != nil {
		t.Fatal("第二次更正失败", err)
	}
	f := db.HcmPerFollowup.Query().Where(follow.Edition(3)).OnlyX(ctx)
	h := db.HcmPerHandoff.GetX(ctx, *f.HandoffID)
	prev := db.HcmPerFollowup.GetX(ctx, x.change.Prior)
	if *f.PriorID != prev.ID || *h.PriorID != *prev.HandoffID || f.ProofRef != x.now.proof {
		t.Fatal("跟进或交接没有承接第二版")
	}
}

// checkReplay65 已被替代的更正原样回读，改动差异或另提新凭据均不可复活旧件。
func (c payrollSigning) checkReplay65(t *testing.T, db *ent.Client, day approvedDay65) {
	t.Helper()
	ctx := viewer.NewSystemViewerContext(t.Context())
	q, x := day.prior, day.next
	x.actor.Command += 3
	if err := c.run65(t, db, q, x); err != nil {
		t.Fatal("历史凭据无法回读", err)
	}
	// 同键异义与新键指向旧版均应拒绝。
	x.change.Difference = "changed"
	if c.run65(t, db, q, x) == nil {
		t.Fatal("同键改差异")
	}
	x.change.Key = "another"
	if c.run65(t, db, q, x) == nil || db.HcmPerFollowup.Query().CountX(ctx) != 3 || db.HcmPerDelivery.Query().CountX(ctx) != 3 {
		t.Fatal("重复投递或绕过现行版")
	}
}
