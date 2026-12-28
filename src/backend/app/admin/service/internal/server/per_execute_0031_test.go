// 以原单和实际审批指令验证发号、占用与碰撞阻断的原子边界。
package server_test

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"

	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmdirectgrant"
	i "go-wind-admin/app/admin/service/internal/data/ent/hcmperidentifier"
	s "go-wind-admin/app/admin/service/internal/data/ent/hcmperseat"
	u "go-wind-admin/app/admin/service/internal/data/ent/hcmperstaffuse"
	"go-wind-admin/app/admin/service/internal/directory"
	"go-wind-admin/app/admin/service/internal/perstore"
	"go-wind-admin/pkg/entgo/viewer"
)

// approved0031 按本次池内实际审批人核看，批准后未现场核实时阻止派发。
func approved0031(t *testing.T) (*approvalEnv, object, *ent.HcmRevision) {
	t.Helper()
	a, draft, spec := entry0037(t, true)
	return a, a.approve0031(t, draft, spec), a.db.Client.HcmRevision.Query().OnlyX(viewer.NewSystemViewerContext(t.Context()))
}

// approve0031 保留审批资格、原件核看和亲验前全部检查，代录与本人填写均经过同一路径。
func (a *approvalEnv) approve0031(t *testing.T, draft, spec object) object {
	t.Helper()
	out := approvalConfirm(t, a.reader, approvalAction(draft, "SUBMIT"))
	a.checker.call(t, approvalPath+"preview", approvalAction(out, "APPROVE"), 400)
	completeView0015(t, a, "independent_checker")
	ap := approvalConfirm(t, a.checker, approvalAction(out, "APPROVE"))
	ctx, db := viewer.NewSystemViewerContext(t.Context()), a.db.Client
	r := db.HcmRevision.Query().OnlyX(ctx)
	// 真实执行按本次批准的到岗日和首个席位段校验依据。
	spec["arrivalDate"], spec["segmentNo"] = r.BusinessDate.Format(time.DateOnly), db.HcmPerSeat.Query().FirstX(ctx).SegmentNo
	spec["revisionId"] = fmt.Sprint(r.ID)
	a.policy(t, "APPROVAL", "entry-"+spec["segmentNo"].(string), spec)
	a.reader.call(t, approvalPath+"preview", entryAction(ap, "DISPATCH"), 403)
	maker := db.HcmDirectGrant.Query().Where(hcmdirectgrant.MembershipID(r.OwnerMemberID), hcmdirectgrant.ItemID("per.entry")).OnlyX(ctx)
	perDirect(t, a.fixture, float64(maker.UserID), "execute")
	a.reader.call(t, approvalPath+"preview", entryAction(ap, "DISPATCH"), 409)
	if db.HcmPerStaffOwner.Query().ExistX(ctx) || db.HcmPerNumberHold.Query().OnlyX(ctx).State != "RESERVED" {
		t.Fatal("未亲验即发号")
	}
	return ap
}

// TestPER0031Arrival 在同一批准和执行事务中取末号、登记本人、工作主号及永久号主。
func TestPER0031Arrival(t *testing.T) {
	a, ap, r := approved0031(t)
	ctx, db := viewer.NewSystemViewerContext(t.Context()), a.db.Client
	(&takeoverSample{approvalEnv: a, before: r}).confirmArrival(t)
	in := pendingAction(t, a.reader, entryAction(ap, "DISPATCH"))
	a.reader.call(t, approvalPath+"change", in, 200)
	a.reader.call(t, approvalPath+"change", in, 200)
	if db.HcmPerNumberHold.Query().OnlyX(ctx).State != "USED" || db.HcmPerSeries.Query().OnlyX(ctx).State != "RECHECK" {
		t.Fatal("未按公司核准水位取末号", db.HcmExecution.Query().OnlyX(ctx).State)
	}
	// 实发结果还要落到本人和实际工作，不能只产生号主。
	owner, d := db.HcmPerStaffOwner.Query().OnlyX(ctx), db.HcmPerDocket.Query().OnlyX(ctx)
	j := db.HcmPerEmployment.Query().OnlyX(ctx)
	if owner.StaffNo != "ST99999" || owner.SubjectKey != d.SubjectKey || d.PersonID == nil || *d.PersonID != j.PersonID || d.Stage != "APPLIED" {
		t.Fatal("永久号主或原单不符")
	}
	num := db.HcmPerIdentifier.Query().Where(i.Kind("STAFF"), i.PersonID(j.PersonID), i.ValueKey(owner.StaffNo)).OnlyX(ctx)
	if db.HcmPerStaffUse.Query().Where(u.OwnerID(owner.ID), u.PersonID(j.PersonID), u.Role("COMPANY")).CountX(ctx) != 1 ||
		db.HcmPerStaffUse.Query().Where(u.OwnerID(owner.ID), u.PersonID(j.PersonID), u.Role("WORK"), u.EmploymentID(j.ID), u.IdentifierID(num.ID)).CountX(ctx) != 1 {
		t.Fatal("没有同事务登记公司和工作用途")
	}
}

// TestPER0031ArrivalFreeze 终审后才发现的旧号保持出勤和预留，绝不单独写工作或实占。
func TestPER0031ArrivalFreeze(t *testing.T) {
	a, ap, r := approved0031(t)
	ctx, db := viewer.NewSystemViewerContext(t.Context()), a.db.Client
	(&takeoverSample{approvalEnv: a, before: r}).confirmArrival(t)
	db.HcmPerStaffOwner.Create().SetTenantID(1).SetCompanyKey("co1").SetStaffNo("ST99999").SetSubjectKey("old").SetProofKey("register").SetRevisionID(r.ID).ExecX(ctx)
	out := approvalConfirm(t, a.reader, entryAction(ap, "DISPATCH"))
	if out["execution"] != "BLOCKED" || db.HcmPerSeries.Query().OnlyX(ctx).State != "FROZEN" || db.HcmPerNumberHold.Query().OnlyX(ctx).State != "WAITING" {
		t.Fatal("碰撞未冻结", out["execution"])
	}
	if db.HcmPerArrival.Query().CountX(ctx) != 2 || db.HcmPerEmployment.Query().ExistX(ctx) || db.HcmPerSeat.Query().Where(s.State("HELD")).CountX(ctx) != 2 {
		t.Fatal("碰撞时丢失原始出勤、预留或错误写工作")
	}
}

// TestPER0031ArrivalRollback 写工作用途失败只能留下原尝试，回查不能再领一次号。
func TestPER0031ArrivalRollback(t *testing.T) {
	a, ap, r := approved0031(t)
	ctx, db := viewer.NewSystemViewerContext(t.Context()), a.db.Client
	(&takeoverSample{approvalEnv: a, before: r}).confirmArrival(t)
	db.HcmPerStaffUse.Use(func(ent.Mutator) ent.Mutator {
		return ent.MutateFunc(func(context.Context, ent.Mutation) (ent.Value, error) {
			return nil, errors.New("合成用途写入失败")
		})
	})
	// 已登记尝试只能回查，号主、工作和实占不能部分提交。
	out := approvalConfirm(t, a.reader, entryAction(ap, "DISPATCH"))
	if out["execution"] != "CHECKING" || db.HcmPerStaffOwner.Query().ExistX(ctx) || db.HcmPerSeries.Query().OnlyX(ctx).VerifiedMax != 99998 ||
		db.HcmPerNumberHold.Query().OnlyX(ctx).State != "RESERVED" || db.HcmPerDocket.Query().OnlyX(ctx).PersonID != nil {
		t.Fatal("回滚后留有发号或人员归属")
	}
	got := approvalConfirm(t, a.reader, entryAction(out, "CHECK"))
	if got["execution"] != "BLOCKED" || db.HcmPerEmployment.Query().ExistX(ctx) || db.HcmPerSeat.Query().Where(s.State("HELD")).CountX(ctx) != 2 {
		t.Fatal("回查重领号或错误转实")
	}
}

// TestPER0034AppliedScope 办成后的门店只看工作期间，不因原登记永久保留在办范围。
func TestPER0034AppliedScope(t *testing.T) {
	a, ap, r := approved0031(t)
	ctx, db := viewer.NewSystemViewerContext(t.Context()), a.db.Client
	(&takeoverSample{approvalEnv: a, before: r}).confirmArrival(t)
	approvalConfirm(t, a.reader, entryAction(ap, "DISPATCH"))
	p := db.HcmPerEmployment.Query().OnlyX(ctx).PersonID
	w := linkWorker{&jobWait0010{db: db}, issueInput(t, a, r).actor}
	// 对照入职前一天，排除已办原单把旧门店带入工作范围。
	scope := perstore.CandidateScope{Tenant: 1, People: []int64{p}, Day: r.BusinessDate.AddDate(0, 0, -1)}
	load := func(c context.Context, tx *ent.Tx) error {
		scope.InProgress = directory.CandidateDockets(c, tx, scope.Tenant)
		return scope.Load(c, tx)
	}
	ensure(t, w.operate(ctx, load))
	if len(scope.Stores) != 0 {
		t.Fatal("办结原单仍被作为在办门店")
	}
	// 入职日重新取锁，判定回调也必须使用新事务。
	scope.Day = *r.BusinessDate
	ensure(t, w.operate(ctx, load))
	if len(scope.Stores) != 1 || scope.Stores[0] != 4001 {
		t.Fatal("丢失现任主店")
	}
}
