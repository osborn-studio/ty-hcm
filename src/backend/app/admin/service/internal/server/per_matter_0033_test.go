// 真实办理入口始终加载其他原单，不能以本公司当前可见记录代替企业范围。
package server_test

import (
	"errors"
	"testing"
	"time"

	"go-wind-admin/app/admin/service/internal/cleanup"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmexecution"
	o "go-wind-admin/app/admin/service/internal/data/ent/hcmorgversion"
	e "go-wind-admin/app/admin/service/internal/data/ent/hcmperexclusion"
	i "go-wind-admin/app/admin/service/internal/data/ent/hcmperidentifier"
	u "go-wind-admin/app/admin/service/internal/data/ent/hcmperstaffuse"
	p "go-wind-admin/app/admin/service/internal/data/ent/position"
	"go-wind-admin/app/admin/service/internal/flow"
	"go-wind-admin/pkg/entgo/viewer"
)

// inbound0033 同人从另一家公司的原任职调入，转出公司保持与入职公司不同。
func inbound0033(t *testing.T, a *approvalEnv, r *ent.HcmRevision, target string) *ent.HcmPerDocket {
	t.Helper()
	ctx, db := viewer.NewSystemViewerContext(t.Context()), a.db.Client
	tx, err := db.Tx(ctx)
	ensure(t, err)
	defer cleanup.Finish(tx.Rollback)
	db = tx.Client()
	c := db.HcmCase.Create().SetTenantID(1).SetBookID(r.BookID).SetCompanyKey("co2").SetBusinessCode("PER").SetObjectKey("move-other").SaveX(ctx)
	day := time.Date(2028, 2, 1, 0, 0, 0, 0, time.UTC)
	// 调入冲突取接收侧实际公司，不以调出方的公司代替。
	term := object{"axis": "TRANSFER", "company": "co2", "effectiveOn": day.Format(time.DateOnly), "target": object{"company": target}}
	raw, sum := digestSpec(t, object{"Term": term})
	v := db.HcmRevision.Create().SetTenantID(1).SetCaseID(c.ID).SetBookID(c.BookID).SetRevisionNo(c.CurrentNo).SetOwnerMemberID(r.OwnerMemberID).
		SetOwnerBindingID(r.OwnerBindingID).SetFormKey("transfer").SetFormVersion("v1").SetBusinessDate(day).SetPayload(raw).SetSnapshot(raw).
		SetApprovalState("APPROVED").SetSubmittedAt(time.Now()).SetSubmitterBindingID(r.OwnerBindingID).SetAcceptNo("approved-move").
		SetFlowRuleID(db.HcmFlowRule.Query().OnlyIDX(ctx)).SaveX(ctx)
	d := db.HcmPerDocket.Create().SetTenantID(1).SetBookID(c.BookID).SetCaseID(c.ID).SetRootCaseID(c.ID).SetRevisionID(v.ID).
		SetKind("MOVE").SetSubjectKey("reg-subject").SetCompanyKey("co2").SetOrgID(4001).SetOwnerMember(r.OwnerMemberID).
		SetOwnerBindingID(r.OwnerBindingID).SetStage("APPROVED").SetFillMode("NONE").SetFillEpoch(1).SetAllowedFields([]byte("[]")).
		SetBasisDigest(sum).SetForm([]byte("{}")).SaveX(ctx)
	ensure(t, tx.Commit())
	return d.Unwrap()
}

// TestPER0033BeforeIssue 已批准调入阻止同公司发单，未遗留入职登记或在办槽。
func TestPER0033BeforeIssue(t *testing.T) {
	a := approvalAt(t, originalCatalog0015, "4001")
	installSeat0032(t, a.fixture)
	onboardFixture(t, a)
	a.completeEntry(t, true)
	a.call(t, approvalPath+"publish", approvalRule(t, a.matchEnv, object{"mode": "PERSON", "personKey": "m2"}), 200)
	ctx, db := viewer.NewSystemViewerContext(t.Context()), a.db.Client
	r := db.HcmRevision.Query().OnlyX(ctx)
	inbound0033(t, a, r, "co1")
	err := issueInput(t, a, r).personIssue0034(ctx, true)
	if !errors.Is(err, flow.ErrConflict) || db.HcmPerRegistration.Query().ExistX(ctx) || db.HcmPerExclusion.Query().ExistX(ctx) {
		t.Fatal("未拒同人接收公司发单或残留在办", err)
	}
}

// TestPER0033AtSubmit 预览之后才出现调入也要拦，退回后只能重新核实。
func TestPER0033AtSubmit(t *testing.T) {
	a, draft, _ := entry0037(t, true)
	ctx, db := viewer.NewSystemViewerContext(t.Context()), a.db.Client
	in := pendingAction(t, a.reader, approvalAction(draft, "SUBMIT"))
	d := inbound0033(t, a, db.HcmRevision.Query().OnlyX(ctx), "co1")
	a.reader.call(t, approvalPath+"change", in, 409)
	if db.HcmPerNumberHold.Query().ExistX(ctx) || db.HcmPerSeat.Query().ExistX(ctx) || db.HcmTask.Query().ExistX(ctx) {
		t.Fatal("冲突后留有号额、席位或任务")
	}
	db.HcmPerDocket.UpdateOne(d).SetStage("SUBMIT").AddVersion(1).ExecX(ctx)
	approvalConfirm(t, a.reader, approvalAction(draft, "SUBMIT"))
}

// TestPER0033AtApproval 不从审批人范围裁剪其他公司申请，真正无关的调入不拦截。
func TestPER0033AtApproval(t *testing.T) {
	for _, dest := range []string{"co1", "co3"} {
		t.Run(dest, func(t *testing.T) {
			a, draft, _ := entry0037(t, true)
			sent := approvalConfirm(t, a.reader, approvalAction(draft, "SUBMIT"))
			completeView0015(t, a, "independent_checker")
			ctx, db := viewer.NewSystemViewerContext(t.Context()), a.db.Client
			// 核看完成后再加入不同调入目标，批准时须重查。
			d := inbound0033(t, a, db.HcmRevision.Query().OnlyX(ctx), dest)
			db.HcmPerDocket.UpdateOne(d).SetStage("BLOCKED").AddVersion(1).ExecX(ctx)
			if dest == "co1" {
				a.checker.call(t, approvalPath+"preview", approvalAction(sent, "APPROVE"), 409)
				return
			}
			approvalConfirm(t, a.checker, approvalAction(sent, "APPROVE"))
		})
	}
}

// TestPER0033AtArrival 办理前再次读取他公司目标，冲突时不得发号、投递或误报未到。
func TestPER0033AtArrival(t *testing.T) {
	a, ap, r := approved0031(t)
	ctx, db := viewer.NewSystemViewerContext(t.Context()), a.db.Client
	(&takeoverSample{approvalEnv: a, before: r}).confirmArrival(t)
	in := pendingAction(t, a.reader, entryAction(ap, "DISPATCH"))
	inbound0033(t, a, r, "co1")
	a.reader.call(t, approvalPath+"change", in, 409)
	if db.HcmPerStaffOwner.Query().ExistX(ctx) || db.HcmExecution.Query().OnlyX(ctx).AttemptNo != 0 || db.HcmPerArrival.Query().CountX(ctx) != 2 {
		t.Fatal("投递前漏查在办")
	}
}

// TestPER0033TransferSlots 送审实际跨公司调动，两侧在办同属一份修订。
func TestPER0033TransferSlots(t *testing.T) {
	a := transferSetup(t, true)
	operator := a.recoveryAgent(t)
	operator = perLoginHTTP(t, a.fixture, operator.login)
	a.allowPeriod(t, "", "")
	ctx, db := viewer.NewSystemViewerContext(t.Context()), a.db.Client
	draft := a.reader.call(t, transferPath+"create", a.source(t, "co2", a.day), 200)
	// 接收侧使用独立的资料权限和号段，不能沿用转出公司设置。
	seedMatrix12(t, a.approvalEnv, "co2")
	p := db.HcmPerPerson.Query().OnlyX(ctx)
	d := docket0015(t, a.approvalEnv, "transfer", p.PersonKey)
	db.HcmPerDocket.UpdateOne(d).SetOtherOrgID(4002).SetPersonID(p.ID).AddVersion(1).ExecX(ctx)
	series0037(t, a.approvalEnv, db.HcmRevision.GetX(ctx, d.RevisionID), "co2")
	receiving0033(t, a)
	originalUse0033(t, a.termEnv)
	sent := approvalConfirm(t, a.reader, approvalAction(draft, "SUBMIT"))
	a.transferSlots0033(t, d, p)
	received := a.receiveMove0033(t, d, p, sent)
	executeMove0033(t, a, received, operator)
	a.assertSteps15(t, d.RevisionID, []string{"receive", "approve"})
}

// receiveMove0033 接收只进入终审，两侧在办和目标号额保持，不能提前发出执行。
func (a *transferEnv) receiveMove0033(t *testing.T, d *ent.HcmPerDocket, p *ent.HcmPerPerson, sent object) object {
	t.Helper()
	row := a.receive15(t, sent)
	a.transferSlots0033(t, d, p)
	ctx := viewer.NewSystemViewerContext(t.Context())
	if a.db.Client.HcmExecution.Query().Where(hcmexecution.RevisionID(d.RevisionID)).ExistX(ctx) {
		t.Fatal("接收后未经终审已有执行")
	}
	return row
}

// receiving0033 接收方引用独立的核准岗位和额度，旧转出工作保留原版证据。
func receiving0033(t *testing.T, a *transferEnv) {
	t.Helper()
	ctx, db := viewer.NewSystemViewerContext(t.Context()), a.db.Client
	org := db.HcmOrgVersion.Query().Where(o.OrgID(4002), o.Status("ON")).OnlyX(ctx)
	raw, digest := digestSpec(t, object{"position": "post2", "quota": "quota2"})
	people := db.HcmPersonBinding.Query().IDsX(ctx)
	rule := db.HcmPerPolicy.Create().SetTenantID(1).SetKind("APPROVAL").SetPolicyKey("new-post").SetRevisionNo(1).SetApprovalRef("review").
		SetValidFrom(a.day).SetSpec(raw).SetDigest(digest).SetState("REQUESTED").SetMakerBindingID(people[0]).SaveX(ctx)
	db.HcmPerPolicy.UpdateOne(rule).SetState("CONFIRMED").SetCheckerBindingID(people[1]).SetDecisionAt(time.Now()).AddVersion(1).ExecX(ctx)
	position := db.Position.Query().Where(p.Code("post2")).OnlyIDX(ctx)
	db.HcmPerPostVersion.Create().SetTenantID(1).SetCompanyKey("co2").SetEmployerKey("co2").SetPolicyID(rule.ID).SetOrgID(4002).
		SetOrgVersionID(org.ID).SetDepartmentID(4002).SetPositionID(int64(position)).SetPositionKey("post2").SetBookID(a.book.ID).
		SetLocationKey("S2").SetQuotaKey("quota2").SetValidFrom(a.day).ExecX(ctx)
	db.HcmPerCapacity.Create().SetTenantID(1).SetCompanyKey("co2").SetPolicyID(rule.ID).SetOrgID(4002).SetPositionKey("post2").
		SetQuotaKey("quota2").SetValidFrom(a.day).SetLimitCount(1).ExecX(ctx)
}

// originalUse0033 转出或离职前须有可按真实标识回查的原工作用途及独立公司主号。
func originalUse0033(t *testing.T, a *termEnv) {
	t.Helper()
	ctx, db := viewer.NewSystemViewerContext(t.Context()), a.db.Client
	j := db.HcmPerEmployment.Query().OnlyX(ctx)
	p := db.HcmPerPerson.Query().OnlyX(ctx)
	staff := db.HcmPerIdentifier.Query().Where(i.Kind("STAFF")).OnlyX(ctx)
	owner := db.HcmPerStaffOwner.Create().SetTenantID(1).SetCompanyKey("co1").SetSubjectKey(p.PersonKey).SetStaffNo(staff.ValueKey).SetProofKey("history").SetRevisionID(staff.RevisionID).SaveX(ctx)
	db.HcmPerStaffUse.Create().SetTenantID(1).SetOriginBookID(j.OriginBookID).SetCompanyKey("co1").SetPersonID(p.ID).SetOwnerID(owner.ID).
		SetRole("WORK").SetIdentifierID(staff.ID).SetEmploymentID(j.ID).SetRevisionID(staff.RevisionID).SetValidFrom(j.ValidFrom).SetNillableValidUntil(j.ValidUntil).ExecX(ctx)
	// 公司主号不随单次工作结束。
	db.HcmPerStaffUse.Create().SetTenantID(1).SetOriginBookID(j.OriginBookID).SetCompanyKey("co1").SetPersonID(p.ID).SetOwnerID(owner.ID).
		SetRole("COMPANY").SetRevisionID(staff.RevisionID).SetValidFrom(j.ValidFrom).ExecX(ctx)
}

// executeMove0033 新公司发新号，同日结束原公司工作号，两个占位同时关闭。
func executeMove0033(t *testing.T, a *transferEnv, sent object, operator *fixture) {
	t.Helper()
	ap := approvalConfirm(t, a.checker, approvalAction(sent, "APPROVE"))
	out := approvalConfirm(t, operator, entryAction(ap, "DISPATCH"))
	ctx, db := viewer.NewSystemViewerContext(t.Context()), a.db.Client
	if out["execution"] != "APPLIED" || db.HcmPerExclusion.Query().Where(e.ClosedAtIsNil()).ExistX(ctx) {
		t.Fatal("调入未落账或遗留在办", out["execution"])
	}
	old := db.HcmPerStaffUse.Query().Where(u.CompanyKey("co1"), u.Role("WORK")).OnlyX(ctx)
	next := db.HcmPerStaffUse.Query().Where(u.CompanyKey("co2"), u.Role("WORK")).OnlyX(ctx)
	if old.ValidUntil == nil || !old.ValidUntil.Equal(a.day) || !next.ValidFrom.Equal(a.day) || next.IdentifierID == nil ||
		db.HcmPerIdentifier.GetX(ctx, *next.IdentifierID).ValueKey != "ST99999" || db.HcmPerNumberHold.Query().OnlyX(ctx).State != "USED" {
		t.Fatal("未按真实雇主同时接续主号")
	}
}

// transferSlots0033 同一人员的双侧在办和接收公司号额均须绑定本修订。
func (a *transferEnv) transferSlots0033(t *testing.T, d *ent.HcmPerDocket, p *ent.HcmPerPerson) {
	t.Helper()
	ctx, db := viewer.NewSystemViewerContext(t.Context()), a.db.Client
	rows := db.HcmPerExclusion.Query().Where(e.CaseID(d.CaseID), e.RevisionID(d.RevisionID), e.SubjectKey(p.PersonKey), e.ClosedAtIsNil()).Order(ent.Asc(e.FieldCompanyKey)).AllX(ctx)
	if len(rows) != 2 || rows[0].CompanyKey == nil || rows[1].CompanyKey == nil || *rows[0].CompanyKey != "co1" || *rows[1].CompanyKey != "co2" || rows[0].SlotKey == rows[1].SlotKey {
		t.Fatal("漏记一侧在办", len(rows))
	}
	if db.HcmPerNumberHold.Query().OnlyX(ctx).RevisionID != d.RevisionID {
		t.Fatal("调入未锁定目标公司号额")
	}

}
