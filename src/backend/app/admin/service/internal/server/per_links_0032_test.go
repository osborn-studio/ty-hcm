// 用两个相邻的核准额度版本验证正式送审、到岗、退回和组织发布。
package server_test

import (
	"context"
	"fmt"
	"os"
	"testing"
	"time"

	"go-wind-admin/app/admin/service/internal/cleanup"
	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/data/ent"
	o "go-wind-admin/app/admin/service/internal/data/ent/hcmorgversion"
	u "go-wind-admin/app/admin/service/internal/data/ent/hcmperseat"
	"go-wind-admin/app/admin/service/internal/orgfacts"
	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/pkg/entgo/viewer"
)

// installSeat0032 隔离旧 HTTP 的政策入口，仅装原有四列键、排他和席位保护，整套保护另由 TestPER0032Guard 验证。
func installSeat0032(t *testing.T, f *fixture) {
	t.Helper()
	db, _ := guardDB14(t, f)
	tx, err := db.BeginTx(t.Context(), nil)
	ensure(t, err)
	defer cleanup.Finish(tx.Rollback)
	for _, file := range []string{"0011_per_guard.sql", "per_seat_exclusion.sql", "per_docket_references.sql", "per_material_references.sql", "per_seat_guard.sql"} {
		ddl, e := os.ReadFile("../data/migrations/" + file)
		ensure(t, e)
		_, e = tx.ExecContext(t.Context(), string(ddl))
		ensure(t, e)
	}
	ensure(t, tx.Commit())
}

// catalog0032 取真实门店版本并写入两个相邻核准期。
func catalog0032(t *testing.T, db *ent.Client, id int64, from time.Time) {
	t.Helper()
	rule := post0032(t, db, id, from)
	split := from.AddDate(0, 0, 1)
	db.HcmPerCapacity.CreateBulk(limit0032(db, rule, id, from).SetValidUntil(split), limit0032(db, rule, id, split)).ExecX(viewer.NewSystemViewerContext(t.Context()))
}

// post0032 先发布岗位及双签依据，再按测试日期设置空缺额度。
func post0032(t *testing.T, db *ent.Client, id int64, from time.Time) int64 {
	t.Helper()
	ctx := viewer.NewSystemViewerContext(t.Context())
	org := db.HcmOrgVersion.Query().Where(o.OrgID(id), o.Status("ON")).OnlyX(ctx)
	raw, digest := digestSpec(t, object{"position": "post1", "quota": "quota1"})
	people := db.HcmPersonBinding.Query().IDsX(ctx)
	rule := db.HcmPerPolicy.Create().SetTenantID(1).SetKind("APPROVAL").SetPolicyKey("post-capacity").SetRevisionNo(1).SetApprovalRef("review").
		SetValidFrom(from).SetSpec(raw).SetDigest(digest).SetState("REQUESTED").SetMakerBindingID(people[0]).SaveX(ctx)
	db.HcmPerPolicy.UpdateOne(rule).SetState("CONFIRMED").SetCheckerBindingID(people[1]).SetDecisionAt(time.Now()).AddVersion(1).ExecX(ctx)
	// 岗位和额度的公司、门店和稳定键必须一致。
	position := db.Position.Query().FirstIDX(ctx)
	db.HcmPerPostVersion.Create().SetTenantID(1).SetCompanyKey("co1").SetEmployerKey("co1").SetPolicyID(rule.ID).SetOrgID(id).
		SetOrgVersionID(org.ID).SetDepartmentID(id).SetPositionID(int64(position)).SetPositionKey("post1").SetBookID(1).
		SetLocationKey("S1").SetQuotaKey("quota1").SetValidFrom(from).ExecX(ctx)
	return rule.ID
}

// limit0032 每个期间只有一个席位。
func limit0032(db *ent.Client, rule, id int64, day time.Time) *ent.HcmPerCapacityCreate {
	return db.HcmPerCapacity.Create().SetTenantID(1).SetCompanyKey("co1").SetPolicyID(rule).SetOrgID(id).SetPositionKey("post1").
		SetQuotaKey("quota1").SetValidFrom(day).SetLimitCount(1)
}

// TestPER0032ReservePublish 在预览后发布名册并预占，组织停用必须等待预留事务结束并重新检查。
func TestPER0032ReservePublish(t *testing.T) {
	x := orgScenario(t)
	id := x.open(t)
	req := structuralRequest(t, x, id, "DISABLE")
	ctx, cancel := context.WithTimeout(viewer.NewSystemViewerContext(t.Context()), 25*time.Second)
	defer cancel()
	installSeat0032(t, x.fixture)
	w := linkSession(ctx, x.db.Client)
	order := orgOrder0032(t, x, w, int64(id.(float64)))
	done := w.waitReservation0032(t, ctx, order)
	// 原预览不能跨过预留直接停用门店。
	x.call(t, orgApply, req, 409)
	ensure(t, <-done)
	if w.db.HcmPerSeat.Query().Where(u.State("HELD")).CountX(ctx) != 2 || w.db.HcmOrgVersion.Query().Where(o.OrgID(int64(id.(float64))), o.Status("ON"), o.ValidUntilIsNil()).CountX(ctx) != 1 {
		t.Fatal("预留或发布结果错误")
	}
}

// orgOrder0032 预约使用同一门店和核准原单，以独立账号执行。
func orgOrder0032(t *testing.T, x *orgFixture, w linkWorker, id int64) data.SeatOrder {
	t.Helper()
	ctx := viewer.NewSystemViewerContext(t.Context())
	p := cyclePerson0010(t, x.fixture, ctx)
	w.db.HcmPersonBinding.Create().SetUserID(int64(w.actor.UserID)).SetPersonKey("seat-checker").SetBoundAt(time.Now()).SetEvidenceRef("checked").ExecX(ctx)
	w.db.Position.Create().SetTenantID(1).SetOrgUnitID(uint32(id)).SetCode("post1").SetName("合成岗位").SetStatus("ON").ExecX(ctx)
	day, err := time.Parse(time.DateOnly, x.today)
	ensure(t, err)
	catalog0032(t, w.db, id, day)
	r := w.db.HcmRevision.GetX(ctx, p.RevisionID)
	need := per.SeatNeed{Job: "planned", Kind: "PRIMARY", Quota: "quota1", FTE: "0", Period: orgfacts.Period{From: x.today}}
	job := data.SeatJob{Need: need, Company: "co1", OrgID: id, Position: "post1", Share: "share", Occupancy: "occ"}
	return data.SeatOrder{Document: seatDocument0032(r), Jobs: []data.SeatJob{job}}
}

// reserveBeforePublish 企业锁一直持有到另一条连接请求组织发布。
func (w linkWorker) reserveBeforePublish(ctx context.Context, q data.SeatOrder) error {
	return w.operate(ctx, func(c context.Context, tx *ent.Tx) error {
		if _, err := q.Reserve(c, tx); err != nil {
			return err
		}
		close(w.start)
		return untilLock0010(c, w.arrive)
	})
}

// TestPER0032ApprovalSlices 送审、转实、退回均须使用整组预留，不能丢失第二片。
func TestPER0032ApprovalSlices(t *testing.T) {
	for _, act := range []string{"RETURN", "DISPATCH"} {
		t.Run(act, func(t *testing.T) { approvalSlices0032(t, act) })
	}
}

// approvalSlices0032 待执行批准件只提供业务事实，不向服务提交单位或版本。
func approvalSlices0032(t *testing.T, act string) {
	t.Helper()
	a := onboardSetup(t)
	installSeat0032(t, a.fixture)
	spec := onboardFixture(t, a)
	ctx, db := viewer.NewSystemViewerContext(t.Context()), a.db.Client
	now := time.Now().UTC()
	day, err := time.Parse(time.DateOnly, now.Format(time.DateOnly))
	ensure(t, err)
	// 跨越岗位版的预留必须覆盖两段，并且日期首尾相接。
	catalog0032(t, db, 4001, day)
	saved := a.submitApproval(t)
	held := db.HcmPerSeat.Query().Where(u.State("HELD")).Order(ent.Asc(u.FieldValidFrom)).AllX(ctx)
	if len(held) != 2 || held[0].ValidUntil == nil || !held[0].ValidUntil.Equal(held[1].ValidFrom) || held[0].UnitKey != "1" || held[1].UnitKey != "1" {
		t.Fatal("没有逐片送审预留", len(held))
	}
	if act == "RETURN" {
		a.returnSlices0032(t, saved, act)
		return
	}
	arrivalSlices0032(t, a, spec, saved)
}

// arrivalSlices0032 核实到岗与全部转实的前后版本同时记录。
func arrivalSlices0032(t *testing.T, a *approvalEnv, spec, saved object) {
	t.Helper()
	approved := approvalConfirm(t, a.checker, approvalAction(saved, "APPROVE"))
	ctx, db := viewer.NewSystemViewerContext(t.Context()), a.db.Client
	rev := db.HcmRevision.Query().OnlyX(ctx)
	spec["arrivalDate"], spec["segmentNo"] = rev.BusinessDate.Format(time.DateOnly), db.HcmPerSeat.Query().FirstX(ctx).SegmentNo
	spec["revisionId"] = fmt.Sprint(rev.ID)
	a.policy(t, "APPROVAL", "entry-"+spec["segmentNo"].(string), spec)
	// 到岗后两段预留都应转成当前任职实占。
	out := approvalConfirm(t, a.reader, entryAction(approved, "DISPATCH"))
	if out["execution"] != "APPLIED" {
		t.Fatal("实际到岗失败", out["execution"])
	}
	id := db.HcmPerSegment.Query().OnlyIDX(ctx)
	if db.HcmPerSeat.Query().Where(u.State("USED"), u.SegmentID(id), u.Version(2)).CountX(ctx) != 2 {
		t.Fatal("实占不完整")
	}
}

// returnSlices0032 核退回凭据覆盖送审时的两段预留。
func (a *approvalEnv) returnSlices0032(t *testing.T, saved object, act string) {
	t.Helper()
	ctx, db := viewer.NewSystemViewerContext(t.Context()), a.db.Client
	q := approvalAction(saved, act)
	q["reason"] = "请更正到岗日"
	approvalConfirm(t, a.checker, q)
	if db.HcmPerSeat.Query().Where(u.State("RELEASED"), u.ReleaseRefNotNil()).CountX(ctx) != 2 {
		t.Fatal("退回漏片")
	}

}

// waitReservation0032 在预留取得企业锁后开始发布，明确竞争次序。
func (w linkWorker) waitReservation0032(t *testing.T, ctx context.Context, order data.SeatOrder) <-chan error {
	t.Helper()
	w.first = true
	w.observe()
	done := make(chan error, 1)
	go func() { done <- w.reserveBeforePublish(ctx, order) }()
	select {
	case <-w.start:
	case err := <-done:
		t.Fatal("预留失败", err)
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	return done
}
