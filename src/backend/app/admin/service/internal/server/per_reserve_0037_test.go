// 从人工登记和公共送审入口核对号额及编制的同事务归属。
package server_test

import (
	"context"
	"fmt"
	"slices"
	"testing"
	"time"

	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/data/ent"
	e "go-wind-admin/app/admin/service/internal/data/ent/hcmperexclusion"
	s "go-wind-admin/app/admin/service/internal/data/ent/hcmperseat"
	"go-wind-admin/app/admin/service/internal/perstore"
	"go-wind-admin/pkg/entgo/viewer"
)

// series0037 单独核准公司工号，上限只剩一号。人员永久号另有序列。
func series0037(t *testing.T, a *approvalEnv, rev *ent.HcmRevision, company string) {
	t.Helper()
	a.openSeries0037(t, rev, company, 99998)
}

// openSeries0037 末号竞争和编制竞争分别按一份、两份空缺核准。
func (a *approvalEnv) openSeries0037(t *testing.T, rev *ent.HcmRevision, company string, maximum int32) {
	t.Helper()
	ctx, db := viewer.NewSystemViewerContext(t.Context()), a.db.Client
	raw, digest := digestSpec(t, object{"companyKey": company, "seriesKey": "staff-" + company, "prefix": "ST", "width": 5})
	people := db.HcmPersonBinding.Query().IDsX(ctx)
	p := db.HcmPerPolicy.Create().SetTenantID(1).SetKind("NUMBER").SetPolicyKey("staff-" + company).SetRevisionNo(1).
		SetApprovalRef("review").SetValidFrom(time.Now().AddDate(0, -1, 0)).SetSpec(raw).SetDigest(digest).
		SetState("REQUESTED").SetMakerBindingID(people[0]).SaveX(ctx)
	db.HcmPerPolicy.UpdateOne(p).SetState("CONFIRMED").SetCheckerBindingID(people[1]).SetDecisionAt(time.Now().Add(-time.Second)).AddVersion(1).ExecX(ctx)
	// 真实建序列，经办和核准身份由测试目录独立提供。
	rule := perstore.NumberRule{TenantID: 1, PolicyID: p.ID, Prefix: "ST", Width: 5, Series: "staff-" + company}
	review := perstore.StaffSeriesReview{Rule: rule, Company: company, PreparedBy: "maker", CheckedBy: "checker", Complete: true, VerifiedMax: maximum}
	q := data.SeriesApproval{Zone: a.book.TimeZone, Review: review, CheckedAt: time.Now(), Revision: rev.ID}
	w := linkSession(ctx, db)
	ensure(t, w.operate(ctx, func(c context.Context, tx *ent.Tx) error { return data.OpenStaffSeries(c, tx, q) }))
}

// entry0037 本人材料资格使用审批公共核看接口，送审前尚无号额、正式人员或实占。
func entry0037(t *testing.T, seat bool) (*approvalEnv, object, object) {
	t.Helper()
	a := approvalAt(t, func(items []object) []object {
		items[0]["objects"].([]object)[0]["key"] = "4001"
		return grantOriginal0015(executionItems(items))
	}, "4001")
	installSeat0032(t, a.fixture)
	spec := onboardFixture(t, a)
	draft := a.completeEntry(t, seat)
	a.call(t, approvalPath+"publish", approvalRule(t, a.matchEnv, object{"mode": "PERSON", "personKey": "m2"}), 200)
	a.prepare0037(t)
	return a, draft, spec
}

// TestPER0037Reservation 两个请求同时送审，同一修订只有一份号额和一组完整席位。
func TestPER0037Reservation(t *testing.T) {
	a, draft, _ := entry0037(t, true)
	one := pendingAction(t, a.reader, approvalAction(draft, "SUBMIT"))
	two := pendingAction(t, a.reader, approvalAction(draft, "SUBMIT"))
	codes := a.raceEntries([]object{one, two})
	if !slices.Equal(codes, []int{200, 409}) {
		t.Fatal("并发送审结果", codes)
	}
	checkNumber0037(t, a, 2)
}

// TestPER0037NoPrehold 全职登记单即使原批准件未要求预占也要送审留足全期，撤回一并归还。
func TestPER0037NoPrehold(t *testing.T) {
	a, draft, _ := entry0037(t, false)
	approvalConfirm(t, a.reader, approvalAction(draft, "SUBMIT"))
	checkNumber0037(t, a, 2)
}

// checkNumber0037 号额和审批都指向原受理号，退审只退本次额，入职在办继续保留。
func checkNumber0037(t *testing.T, a *approvalEnv, seats int) {
	t.Helper()
	ctx, db := viewer.NewSystemViewerContext(t.Context()), a.db.Client
	r := db.HcmRevision.Query().OnlyX(ctx)
	h, err := db.HcmPerNumberHold.Query().Only(ctx)
	if err != nil || h.State != "RESERVED" || h.CaseID != r.CaseID || h.RevisionID != r.ID || h.AcceptNo != *r.AcceptNo || h.OwnerID != nil {
		t.Fatal("缺少本单受理号额", err)
	}
	if db.HcmPerStaffOwner.Query().ExistX(ctx) || db.HcmPerSeat.Query().Where(s.State("HELD")).CountX(ctx) != seats || db.HcmTask.Query().CountX(ctx) != 1 {
		t.Fatal("提前发号或重复预留")
	}
	// 走原经办人撤回，重开稿仍有唯一入职在办。
	q := object{"caseId": fmt.Sprint(r.CaseID), "revisionNo": fmt.Sprint(r.RevisionNo), "version": fmt.Sprint(r.Version), "generation": float64(1)}
	out := approvalConfirm(t, a.reader, approvalAction(q, "WITHDRAW"))
	if out["revisionNo"] != "2" || db.HcmPerNumberHold.GetX(ctx, h.ID).State != "RETURNED" || db.HcmPerSeat.Query().Where(s.State("RELEASED")).CountX(ctx) != seats ||
		db.HcmPerExclusion.Query().Where(e.ClosedAtIsNil()).CountX(ctx) != 1 {
		t.Fatal("撤回未按修订归还全部差额")
	}
}

// prepare0037 建立真实核准岗位和工号序列，发单不提前预留。
func (a *approvalEnv) prepare0037(t *testing.T) {
	t.Helper()
	ctx, db := viewer.NewSystemViewerContext(t.Context()), a.db.Client
	r := db.HcmRevision.Query().OnlyX(ctx)
	day, err := time.Parse(time.DateOnly, time.Now().UTC().Format(time.DateOnly))
	ensure(t, err)
	catalog0032(t, db, 4001, day)
	series0037(t, a, r, "co1")
	ensure(t, issueInput(t, a, r).personIssue0034(ctx, true))
	// 先完成发单，后续本人资料由独立核验覆盖。
	row := db.HcmPerDocket.Query().OnlyX(ctx)
	row = db.HcmPerDocket.UpdateOne(row).SetStage("VERIFY").AddVersion(1).SaveX(ctx)
	asset0015(t, a, row)
	if db.HcmPerSeat.Query().ExistX(ctx) || db.HcmPerNumberHold.Query().ExistX(ctx) || db.HcmPerStaffOwner.Query().ExistX(ctx) {
		t.Fatal("发单提前占额或发号")
	}

}
