// 对照本人登记、现成审批池和到岗流程验证补查同名及新修订送审。
package server_test

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"go-wind-admin/app/admin/service/internal/cleanup"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmcommand"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmdirectgrant"
	n "go-wind-admin/app/admin/service/internal/data/ent/hcmpernumberhold"
	s "go-wind-admin/app/admin/service/internal/data/ent/hcmperseat"
	"go-wind-admin/pkg/entgo/viewer"
)

// TestPER0037LateName 批准后新增同名仍需核对，查明不同人后沿用原批准和亲验。
func TestPER0037LateName(t *testing.T) {
	a, ap, r := approved0031(t)
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	v := &takeoverSample{approvalEnv: a, before: r, docket: db.HcmPerDocket.Query().OnlyX(ctx)}
	v.confirmArrival(t)
	q := entryAction(ap, "DISPATCH")
	a.reader.call(t, approvalPath+"preview", q, 200)
	// 亲验存在也不得跳过批准后新增的同名核实。
	pending := v.lateName0037(t)
	a.reader.call(t, approvalPath+"preview", q, 409)
	if db.HcmPerStaffOwner.Query().ExistX(ctx) {
		t.Fatal("未核同名已经发号")
	}
	a.finishName0037(t, pending)
	approvalConfirm(t, a.reader, q)
	if db.HcmTask.Query().CountX(ctx) != 1 || !db.HcmPerStaffOwner.Query().ExistX(ctx) {
		t.Fatal("核清同名后未沿原批准执行")
	}
}

// TestPER0037WaitInspection 仍未亲验时，独立核清同名也不能变成已查验。
func TestPER0037WaitInspection(t *testing.T) {
	a, ap, r := approved0031(t)
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	v := &takeoverSample{approvalEnv: a, before: r, docket: db.HcmPerDocket.Query().OnlyX(ctx)}
	a.finishName0037(t, v.lateName0037(t))
	q := entryAction(ap, "DISPATCH")
	a.reader.call(t, approvalPath+"preview", q, 409)
	// 原批准不变，仍由实际亲验的事实触发到岗。
	if db.HcmPerDocket.Query().OnlyX(ctx).Stage != "ARRIVAL" || db.HcmPerStaffOwner.Query().ExistX(ctx) {
		t.Fatal("核清同名后越过亲验")
	}
	v.confirmArrival(t)
	approvalConfirm(t, a.reader, q)
}

// finishName0037 独立核对人只办当前候选。
func (a *approvalEnv) finishName0037(t *testing.T, pending *ent.HcmPerReview) {
	t.Helper()
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	m := db.HcmDirectGrant.Query().Where(hcmdirectgrant.ItemID("per.approve")).OnlyX(ctx)
	db.HcmPerReview.UpdateOne(pending).SetCheckMemberID(m.MembershipID).SetCheckBindingID(m.BindingID).SetCheckActorKey("m2").
		SetCheckCommandID(pending.CommandID).SetState("COMPLETED").SetVerdict("DISTINCT").AddVersion(1).ExecX(ctx)
}

// lateName0037 待核名单引用另一份已办成档案，隔离同名判定与同人冲突。
func (a *takeoverSample) lateName0037(t *testing.T) *ent.HcmPerReview {
	t.Helper()
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	d, p := a.docket, a.candidate0037(t)
	cmd := db.HcmCommand.Query().Where(hcmcommand.ActionCode("PER_APPROVE")).OnlyX(ctx)
	return db.HcmPerReview.Create().SetTenantID(1).SetBookID(d.BookID).SetRevisionID(d.RevisionID).SetCandidateID(p.ID).SetObjectKey(p.PersonNo).
		SetMemberID(d.OwnerMember).SetBindingID(d.OwnerBindingID).SetActorKey("m1").SetCommandID(cmd.ID).SetGeneration(1).
		SetKind("NAME").SetMatchEpoch(d.MatchEpoch).SetSetDigest("group").SetBasisDigest("checked-set").SetState("PENDING").SaveX(ctx)
}

// candidate0037 旧来源在相同门店有不同的受控身份标识和独立核准。新核验不能复用旧凭据。
func (a *takeoverSample) candidate0037(t *testing.T) *ent.HcmPerPerson {
	t.Helper()
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	d, r := a.docket, a.before
	tx, err := db.Tx(ctx)
	ensure(t, err)
	defer cleanup.Finish(tx.Rollback)
	c := tx.HcmCase.Create().SetTenantID(1).SetBookID(d.BookID).SetBusinessCode("PER").SetCompanyKey(d.CompanyKey).SetObjectKey("P0037").SaveX(ctx)
	snap, _ := digestSpec(t, object{"store": a.store, "company": d.CompanyKey, "sourceKey": "prior"})
	rev := tx.HcmRevision.Create().SetTenantID(1).SetBookID(d.BookID).SetCaseID(c.ID).SetRevisionNo(c.CurrentNo).
		SetOwnerMemberID(d.OwnerMember).SetOwnerBindingID(d.OwnerBindingID).SetFormKey("entry").SetFormVersion("v1").SetBusinessDate(*r.BusinessDate).
		SetPayload(snap).SetApprovalState("APPROVED").SetSubmittedAt(time.Now()).SetSnapshot(snap).SetFlowRuleID(*r.FlowRuleID).
		SetSubmitterBindingID(d.OwnerBindingID).SetAcceptNo("prior").SaveX(ctx)
	ensure(t, tx.Commit())
	return a.distinct0037(t, rev)
}

// distinct0037 核实际证件与人员版本，不能使用空的同名占位结论。
func (a *takeoverSample) distinct0037(t *testing.T, rev *ent.HcmRevision) *ent.HcmPerPerson {
	t.Helper()
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	d, r := a.docket, a.before
	// 现有兼容来源要求独立核准及候选版本，不能仅凭姓名假定异人。
	p := db.HcmPerPerson.Create().SetTenantID(1).SetOriginBookID(d.BookID).SetRevisionID(rev.ID).SetPersonKey("key-P0037").
		SetPersonNo("P0037").SetDisplayName("合成员工").SetState("ACTIVE").SetProofRef("origin").SaveX(ctx)
	db.HcmPerIdentifier.Create().SetTenantID(1).SetOriginBookID(d.BookID).SetRevisionID(rev.ID).SetPersonID(p.ID).
		SetKind("VERIFIED").SetNamespace("test").SetSourceKey("verify").SetValueKey(strings.Repeat("d", 64)).SetProofRef("prior").SetValidFrom(*r.BusinessDate).ExecX(ctx)
	_, sum := digestSpec(t, sourceRow())
	a.policy(t, "APPROVAL", "distinct-row-a", object{"bookId": fmt.Sprint(d.BookID), "store": a.store, "company": d.CompanyKey, "sourceKey": "row-a", "sourceVersion": "1",
		"fileDigest": sum, "reviewer": "m2", "decision": "DISTINCT", "candidateKey": p.PersonKey, "candidateVersion": fmt.Sprint(p.Version)})
	return p
}

// TestPER0037Return 审批人退回、原经办补交，原有额度和核看证据均不能复用。
func TestPER0037Return(t *testing.T) {
	a, draft, _ := entry0037(t, true)
	ctx, db := viewer.NewSystemViewerContext(t.Context()), a.db.Client
	sent := approvalConfirm(t, a.reader, approvalAction(draft, "SUBMIT"))
	old := db.HcmPerDocket.Query().OnlyX(ctx)
	completeView0015(t, a, "independent_checker")
	q := approvalAction(sent, "RETURN")
	q["reason"] = "请重新核对入职材料"
	next := approvalConfirm(t, a.checker, q)
	// 单据保留在办，只退此次新增的两段预留和本次号额。
	d := db.HcmPerDocket.GetX(ctx, old.ID)
	a.returned0037(t, old, d)
	asset0015(t, a, d)
	resubmitted := approvalConfirm(t, a.reader, approvalAction(next, "SUBMIT"))
	if db.HcmPerNumberHold.Query().Where(n.RevisionID(d.RevisionID), n.State("RESERVED")).CountX(ctx) != 1 ||
		db.HcmPerSeat.Query().Where(s.RevisionID(d.RevisionID), s.State("HELD")).CountX(ctx) != 2 {
		t.Fatal("重送未独立预留")
	}
	a.checker.call(t, approvalPath+"preview", approvalAction(resubmitted, "APPROVE"), 400)
	completeView0015(t, a, "independent_checker")
	approvalConfirm(t, a.checker, approvalAction(resubmitted, "APPROVE"))
}

// returned0037 原审保留退回依据及单号，新的在办尚未送审。
func (a *approvalEnv) returned0037(t *testing.T, old, d *ent.HcmPerDocket) {
	t.Helper()
	ctx, db := viewer.NewSystemViewerContext(t.Context()), a.db.Client
	e := db.HcmPerExclusion.Query().OnlyX(ctx)
	if d.RevisionID == old.RevisionID || e.RevisionID != d.RevisionID || e.ClosedAt != nil || d.Stage != "RETURNED" ||
		db.HcmRevision.GetX(ctx, old.RevisionID).ApprovalState != "RETURNED" || db.HcmRevision.GetX(ctx, d.RevisionID).ApprovalState != "DRAFT" {
		t.Fatal("错误的退回版本或在办")
	}
	if db.HcmPerNumberHold.Query().Where(n.RevisionID(old.RevisionID), n.State("RETURNED")).CountX(ctx) != 1 ||
		db.HcmPerSeat.Query().Where(s.RevisionID(old.RevisionID), s.State("RELEASED")).CountX(ctx) != 2 {
		t.Fatal("原号额或编制未归还")
	}
}

// TestPER0037ExceptionReturn 有资格时不能暂停。无人时先保留号额与两片预留，核清后才退回。
func TestPER0037ExceptionReturn(t *testing.T) {
	a, draft, _ := entry0037(t, true)
	agent := a.approvalAgent(t, "recover", "exception_return")
	sent := approvalConfirm(t, a.reader, approvalAction(draft, "SUBMIT"))
	agent.call(t, approvalPath+"preview", approvalAction(sent, "SUSPEND"), 403)
	originalUse0015(t, false)
	blocked := approvalConfirm(t, agent, approvalAction(sent, "SUSPEND"))
	ctx, db := viewer.NewSystemViewerContext(t.Context()), a.db.Client
	old := db.HcmPerDocket.Query().OnlyX(ctx)
	if db.HcmTask.Query().OnlyX(ctx).State != "BLOCKED" || db.HcmPerNumberHold.Query().OnlyX(ctx).State != "RESERVED" ||
		db.HcmPerSeat.Query().Where(s.State("HELD")).CountX(ctx) != 2 {
		t.Fatal("无人核看时未受阻或提前释放预留")
	}
	// 例外退回仍须按原修订核查并只生成一个待补新稿。
	q := approvalAction(blocked, "EXCEPTION_RETURN")
	q["reason"] = "重查仍无人可核，退回本次入职"
	approvalConfirm(t, agent, q)
	a.returned0037(t, old, db.HcmPerDocket.GetX(ctx, old.ID))
	if db.HcmExecution.Query().ExistX(ctx) || db.HcmRevision.Query().CountX(ctx) != 2 {
		t.Fatal("例外退回后多出执行或修订")
	}
}
