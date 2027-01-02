// 批准后原经办与实际亲验人分别核对，使用真实审批路由、投递和本地处理方。
package server_test

import (
	"fmt"
	"slices"
	"testing"
	"time"

	"go-wind-admin/app/admin/service/internal/cleanup"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmbookorg"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmcommand"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmdirectgrant"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmexecution"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmorgversion"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmpercounter"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmpereffect"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperpolicy"
	"go-wind-admin/app/admin/service/internal/data/ent/position"
	"go-wind-admin/pkg/entgo/viewer"

	"github.com/stretchr/testify/require"
)

// arrivalItems16 同一目录分别列出接手、经办、审批和执行资格。
func arrivalItems16(items []object) []object {
	base := takeoverItems(slices.Clone(items))
	exec := executionItems(slices.Clone(items))
	return append(base, exec[len(exec)-2:]...)
}

// arrivalOwner16 在终审前登记原单，让接手和执行使用同一份批准及指令。
func arrivalOwner16(t *testing.T) *registeredExecution {
	t.Helper()
	a := approvalAt(t, arrivalItems16, "4001")
	officer := a.approvalAgent(t, "takeover", "entry", "execute")
	reasonVault0016(t, officer)
	spec := onboardFixture(t, a)
	sent := a.submitApproval(t)
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	row := db.HcmRevision.Query().OnlyX(ctx)
	d := seedDocket0016(t, a, row)
	got := approvalConfirm(t, a.checker, approvalAction(sent, "APPROVE"))
	sample := &takeoverSample{approvalEnv: a, officer: officer, docket: d, before: db.HcmRevision.GetX(ctx, row.ID)}
	return &registeredExecution{sample, spec, got}
}

// takeArrival16 接手后仍沿用原批准和原执行，不得移交亲验结果。
func (a *registeredExecution) takeArrival16(t *testing.T) object {
	t.Helper()
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	g := db.HcmDirectGrant.Query().Where(hcmdirectgrant.ItemID("per.takeover")).OnlyX(ctx)
	q := approvalAction(a.ready, "TAKEOVER")
	q["reason"], q["takeoverMemberId"] = "原人不能办理", g.MembershipID
	got := approvalConfirm(t, a.officer, q)
	if db.HcmPerDocket.GetX(ctx, a.docket.ID).OwnerMember != g.MembershipID || db.HcmPerArrival.Query().ExistX(ctx) {
		t.Fatal("未移交核实职责或擅自继承亲验")
	}
	return got
}

// inspectOther16 以独立执行人的真实成员和绑定登记报到、亲验、确认，不写原经办身份。
func (a *registeredExecution) inspectOther16(t *testing.T) {
	t.Helper()
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	r := a.before
	c := db.HcmCommand.Query().Where(hcmcommand.ActionCode("PER_APPROVE")).OnlyX(ctx)
	e := db.HcmExecution.Query().OnlyX(ctx)
	g := db.HcmDirectGrant.Query().Where(hcmdirectgrant.ItemID("per.execute")).OnlyX(ctx)
	// 以实办成员绑定和本单原指令作为亲验依据。
	fact := func(kind string, n int64) *ent.HcmPerArrivalCreate {
		return db.HcmPerArrival.Create().SetTenantID(1).SetBookID(1).SetRevisionID(r.ID).SetCaseID(r.CaseID).
			SetMemberID(g.MembershipID).SetBindingID(g.BindingID).SetActorKey("m3").SetCommandID(c.ID).
			SetKind(kind).SetEpisodeKey("arrival").SetFactNo(n).SetActualDay(*r.BusinessDate).SetProofRef("reported").SetBasisDigest(e.InputDigest)
	}
	report := fact("REPORT", 1).SaveX(ctx)
	check := fact("INSPECT", 2).SetPriorID(report.ID).SetInspectedAt(c.CreatedAt).SaveX(ctx)
	db.HcmPerArrivalCheck.Create().SetTenantID(1).SetBookID(1).SetRevisionID(r.ID).SetCaseID(r.CaseID).SetTryKey("confirmed").
		SetArrivalID(report.ID).SetInspectionID(check.ID).SetEntryExecID(e.ID).SetEdition(1).SetState("CONFIRMED").SetBlocks([]byte("[]")).SetCommandID(c.ID).ExecX(ctx)
}

// applyOnce16 同键确认两次，实际人员、处理回执与批准均只产生一次。
func (a *registeredExecution) applyOnce16(t *testing.T) {
	t.Helper()
	a.applyAdded16(t, 1)
}

// applyAdded16 新人增加一名，原员工办理其他公司入职时不增加档案。
func (a *registeredExecution) applyAdded16(t *testing.T, added int) {
	t.Helper()
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	people := db.HcmPerPerson.Query().CountX(ctx)
	q := entryAction(a.ready, "DISPATCH")
	got := approvalConfirm(t, a.officer, q)
	replay := a.officer.call(t, approvalPath+"change", q, 200)
	if got["execution"] != "APPLIED" || replay["execution"] != "APPLIED" {
		t.Fatal("实际处理或回读未完成")
	}
	e := db.HcmExecution.Query().Where(hcmexecution.RevisionID(a.before.ID)).OnlyX(ctx)
	approved := db.HcmCommand.Query().Where(hcmcommand.ActionCode("PER_APPROVE"), hcmcommand.ObjectKey(fmt.Sprintf("case:%d", a.before.CaseID)))
	// 已有实际提交人时优先于登记经办。
	initiator := a.before.OwnerBindingID
	if a.before.SubmitterBindingID != nil {
		initiator = *a.before.SubmitterBindingID
	}
	// 实际生效与原办理人、原批准对应，接手不能引起二次审批或二次投递。
	if e.AttemptNo != 1 || e.ReceiptKey == nil || e.InitiatorBindingID != initiator || db.HcmPerPerson.Query().CountX(ctx) != people+added ||
		db.HcmPerEffect.Query().Where(hcmpereffect.RevisionID(a.before.ID)).CountX(ctx) != 1 || approved.CountX(ctx) != 1 {
		t.Fatal("重复生效、重新审批或原提交身份改变")
	}
}

// TestPER0016DisabledArrival 原经办停用，有无接手都不妨碍独立人员实际亲验、到岗派发。
func TestPER0016DisabledArrival(t *testing.T) {
	for _, mode := range []string{"无人接手", "先接手"} {
		t.Run(mode, func(t *testing.T) {
			a := arrivalOwner16(t)
			editorAction(t, a.fixture, a.executionOwner(t), "DISABLE")
			if mode == "先接手" {
				a.takeArrival16(t)
			}
			authorizeOnboard(t, a.approvalEnv, a.spec)
			a.inspectOther16(t)
			a.applyOnce16(t)
		})
	}
}

// TestPER0016ScopeArrival 仅失范围须等原授权恢复，接手不能解除原批准的复核。
func TestPER0016ScopeArrival(t *testing.T) {
	for _, mode := range []string{"无人接手", "先接手"} {
		t.Run(mode, func(t *testing.T) {
			a := arrivalOwner16(t)
			a.revokeEntry0016(t)
			if mode == "先接手" {
				a.takeArrival16(t)
			}
			authorizeOnboard(t, a.approvalEnv, a.spec)
			a.inspectOther16(t)
			a.ownerLapsed16(t)
			perDirect(t, a.fixture, a.executionOwner(t), "entry")
			a.applyOnce16(t)
		})
	}
}

// TestPER0016ReboundArrival 仍在职的同人换绑也不能承接原提交绑定。
func TestPER0016ReboundArrival(t *testing.T) {
	a := arrivalOwner16(t)
	rebindExportReader(t, a.approvalEnv)
	a.takeArrival16(t)
	authorizeOnboard(t, a.approvalEnv, a.spec)
	a.inspectOther16(t)
	denied := a.officer.call(t, approvalPath+"preview", entryAction(a.ready, "DISPATCH"), 409)
	// 换绑续授权也没有用，不能照着过期的说法去找人续。
	require.Equal(t, "PER_CONFLICT", denied["reason"])
}

// ownerLapsed16 原经办人授权失效时说明原因和找谁续，不写出是谁，单据保持原样。
func (a *registeredExecution) ownerLapsed16(t *testing.T) {
	t.Helper()
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	before := db.HcmExecution.Query().Where(hcmexecution.RevisionID(a.before.ID)).OnlyX(ctx)
	denied := a.officer.call(t, approvalPath+"preview", entryAction(a.ready, "DISPATCH"), 409)
	require.Equal(t, "PER_ENTRY_OWNER_LAPSED", denied["reason"])
	require.Equal(t, "原经办人的入职办理授权已过期或被收回，请联系系统管理员续上后再办理。", denied["message"])
	// 没有派发，也没有改动执行记录。
	after := db.HcmExecution.Query().Where(hcmexecution.RevisionID(a.before.ID)).OnlyX(ctx)
	require.Equal(t, before.Version, after.Version)
	require.Zero(t, after.AttemptNo)
}

// TestPER0016ExpiredArrival 授权自然到期和被收回同样处理，续上后按原批准办成。
func TestPER0016ExpiredArrival(t *testing.T) {
	a := arrivalOwner16(t)
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	g := db.HcmDirectGrant.Query().Where(hcmdirectgrant.MembershipID(a.docket.OwnerMember), hcmdirectgrant.ItemID("per.entry")).OnlyX(ctx)
	end := g.ValidUntil
	db.HcmDirectGrant.UpdateOne(g).SetValidUntil(time.Now().UTC().Add(-time.Second)).AddVersion(1).ExecX(ctx)
	authorizeOnboard(t, a.approvalEnv, a.spec)
	a.inspectOther16(t)
	a.ownerLapsed16(t)
	// 虚构授权恢复原到期时刻，相当于管理员续期。
	db.HcmDirectGrant.UpdateOneID(g.ID).SetValidUntil(end).AddVersion(1).ExecX(ctx)
	a.applyOnce16(t)
}

// TestPER0016LeftArrival 当前雇佣已凭离职原单结束，撤权和结束绑定不能把离职误判为换绑。
func TestPER0016LeftArrival(t *testing.T) {
	a := execution0017(t)
	a.revokeEntry0016(t)
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	loc, err := time.LoadLocation(a.book.TimeZone)
	ensure(t, err)
	end, err := time.Parse(time.DateOnly, time.Now().In(loc).Format(time.DateOnly))
	ensure(t, err)
	p := db.HcmPerPerson.Create().SetTenantID(1).SetOriginBookID(1).SetRevisionID(a.before.ID).SetPersonKey("m1").
		SetPersonNo("old01").SetDisplayName("原经办").SetProofRef("verified").SetState("ACTIVE").SaveX(ctx)
	a.endedJob16(t, p.ID, end)
	// 核准的雇佣结束与当前账号原绑定终止分别有据。
	db.HcmPersonBinding.UpdateOneID(a.before.OwnerBindingID).SetEndedAt(time.Now().UTC()).AddVersion(1).ExecX(ctx)
	authorizeOnboard(t, a.approvalEnv, a.spec)
	a.officer.call(t, approvalPath+"preview", entryAction(a.ready, "BLOCK"), 409)
	a.inspectOther16(t)
	a.applyOnce16(t)
}

// endedJob16 主职与雇佣完整重叠，一次写入有凭证的合成离职记录。
func (a *registeredExecution) endedJob16(t *testing.T, person int64, end time.Time) {
	t.Helper()
	ctx := viewer.NewSystemViewerContext(t.Context())
	tx, err := a.db.Client.Tx(ctx)
	ensure(t, err)
	defer cleanup.Finish(tx.Rollback)
	job := tx.HcmPerEmployment.Create().SetTenantID(1).SetOriginBookID(1).SetRevisionID(a.before.ID).SetPersonID(person).SetEmploymentNo("prior").
		SetEmployerKey("co1").SetRelationKind("full").SetRelationProof("employment").SetLastEventID(tx.HcmEvent.Query().FirstIDX(ctx)).
		SetValidFrom(end.AddDate(-1, 0, 0)).SetValidUntil(end).SetExitRef("approved-exit").SaveX(ctx)
	// 已结束的主职不占用本次入职的名额。
	tx.HcmPerSegment.Create().SetTenantID(1).SetOriginBookID(1).SetRevisionID(a.before.ID).SetEmploymentID(job.ID).
		SetValidFrom(job.ValidFrom).SetValidUntil(end).SetKind("PRIMARY").SetSegmentNo("prior").SetOrgID(4001).
		SetWorksiteKey("S1").SetSiteZone(a.book.TimeZone).SetPositionKey("post1").SetShareKey("prior").SetFte("1").
		SetQuotaKey("prior").SetOccupancyKey("prior").SetPayGroup("pay1").SetPayorKey("co1").SetCurrency("CNY").SetProofRef("approved").ExecX(ctx)
	ensure(t, tx.Commit())
}

// TestPER0016InspectorDisabled 经办同时是查验人时，停用后不能沿用查验人身份。
func TestPER0016InspectorDisabled(t *testing.T) {
	a := execution0017(t)
	authorizeOnboard(t, a.approvalEnv, a.spec)
	a.enableArrival0017(t)
	editorAction(t, a.fixture, a.executionOwner(t), "DISABLE")
	q := entryAction(a.ready, "DISPATCH")
	a.reader.call(t, approvalPath+"preview", q, 401)
	a.officer.call(t, approvalPath+"preview", q, 403)
}

// TestPER0016UncertainOwner 临时锁定使账号从团队消失，既不能当作停用，也不能归到离职。
func TestPER0016UncertainOwner(t *testing.T) {
	a := arrivalOwner16(t)
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	db.User.UpdateOneID(uint32(a.executionOwner(t))).SetLockedUntil(time.Now().Add(time.Hour)).ExecX(ctx)
	g := db.HcmDirectGrant.Query().Where(hcmdirectgrant.ItemID("per.takeover")).OnlyX(ctx)
	q := approvalAction(a.ready, "TAKEOVER")
	q["reason"], q["takeoverMemberId"] = "原人已停用", g.MembershipID
	a.officer.call(t, approvalPath+"preview", q, 403)
	authorizeOnboard(t, a.approvalEnv, a.spec)
	a.inspectOther16(t)
	a.officer.call(t, approvalPath+"preview", entryAction(a.ready, "DISPATCH"), 409)
}

// TestPER0016TermDisabled 已批准的异动仍须核实原提交人。
func TestPER0016TermDisabled(t *testing.T) {
	a := move0017(t)
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	id := db.HcmPersonBinding.GetX(ctx, a.row.OwnerBindingID).UserID
	editorAction(t, a.fixture, float64(id), "DISABLE")
	a.officer.call(t, approvalPath+"preview", entryAction(a.ready, "DISPATCH"), 409)
	if db.HcmExecution.Query().Where(hcmexecution.RevisionID(a.row.ID)).OnlyX(ctx).AttemptNo != 0 {
		t.Fatal("异动提交人停用后仍尝试投递")
	}
}

// TestPER0016NoShowOwner 仅失范围不能确认未到，原经办停用后由有权核实人按原依据确认。
func TestPER0016NoShowOwner(t *testing.T) {
	a := execution0017(t)
	a.spec["arrivalState"] = "CANCELLED"
	authorizeOnboard(t, a.approvalEnv, a.spec)
	reasonVault0016(t, a.officer)
	a.revokeEntry0016(t)
	q := cancel0017(a.ready, "NO_SHOW")
	a.officer.call(t, approvalPath+"preview", q, 409)
	editorAction(t, a.fixture, a.executionOwner(t), "DISABLE")
	if approvalConfirm(t, a.officer, q)["execution"] != "TERMINATED" {
		t.Fatal("原经办停用阻断核准未到岗")
	}
}

// arrivalSpec16 复用接手夹具已有组织，只补实际到岗和任职所需依据。
func arrivalSpec16(t *testing.T, a *approvalEnv) object {
	t.Helper()
	arrivalOrgs16(t, a)
	arrivalCounter16(t, a)
	return object{"orgId": "4001", "bookId": fmt.Sprint(a.book.ID), "service": "PER_ENTRY", "authority": "LOCAL", "store": "4001", "company": "co1",
		"position": "post1", "quota": "quota1", "worksite": "S1", "relation": "full", "status": "PROBATION", "zone": a.book.TimeZone, "payGroup": "pay1",
		"operator": "store-manager", "legal": "co1", "declarant": "tax1", "center": "store-center", "calendar": "cal1", "ratio": "1",
		"payor": "co1", "currency": "CNY", "sourceKey": "row-a", "sourceVersion": "1", "attendance": "arrival-note", "arrivalState": "ARRIVED"}
}

// arrivalOrgs16 复用已有组织，只补实际到岗和任职所需的门店及岗位。
func arrivalOrgs16(t *testing.T, a *approvalEnv) {
	t.Helper()
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	seedMatrix12(t, a, "co1")
	_, start := entryOriginDay(t, a.book.TimeZone)
	if !db.HcmOrgVersion.Query().Where(hcmorgversion.OrgID(4001)).ExistX(ctx) {
		start = onboardTree(t, a)
	}
	if !db.Position.Query().Where(position.TenantID(1), position.Code("post1")).ExistX(ctx) {
		db.Position.Create().SetTenantID(1).SetOrgUnitID(4001).SetCode("post1").SetName("合成店员").SetStatus("ON").ExecX(ctx)
	}
	if !db.HcmBookOrg.Query().Where(hcmbookorg.TenantID(1), hcmbookorg.BookID(a.book.ID), hcmbookorg.OrgID(4001), hcmbookorg.Purpose("PRIMARY"), hcmbookorg.Business("HR")).ExistX(ctx) {
		db.HcmBookOrg.Create().SetTenantID(1).SetBookID(a.book.ID).SetOrgID(4001).SetPurpose("PRIMARY").SetBusiness("HR").
			SetValidFrom(start).SetEvidence("批准范围").ExecX(ctx)
	}
}

// arrivalCounter16 只在本夹具缺少永久号规则时核准规则和起始计数。
func arrivalCounter16(t *testing.T, a *approvalEnv) {
	t.Helper()
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	rule, err := db.HcmPerPolicy.Query().Where(hcmperpolicy.TenantID(1), hcmperpolicy.Kind("NUMBER"), hcmperpolicy.PolicyKey("people")).Only(ctx)
	if ent.IsNotFound(err) {
		rule = a.policy(t, "NUMBER", "people", object{"series": "permanent", "prefix": "P", "width": 4, "company": "co1"})
	} else {
		ensure(t, err)
	}
	if !db.HcmPerCounter.Query().Where(hcmpercounter.TenantID(a.book.TenantID), hcmpercounter.SeriesKey("permanent")).ExistX(ctx) {
		db.HcmPerCounter.Create().SetTenantID(a.book.TenantID).SetSeriesKey("permanent").SetNextValue(7).SetPolicyID(rule.ID).ExecX(ctx)
	}
}

// resubmittedArrival16 接手人重送并获批后仍保持当前办理代和原批准指令。
func resubmittedArrival16(t *testing.T) *registeredExecution {
	t.Helper()
	a := takeoverFixtureItems(t, func(items []object) []object { return grantOriginal0015(arrivalItems16(items)) })
	installPool0015(t, a.fixture)
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	grant := db.HcmDirectGrant.Query().Where(hcmdirectgrant.ItemID("per.takeover")).OnlyX(ctx)
	perDirect(t, a.fixture, float64(grant.UserID), "approve")
	a.call(t, approvalPath+"publish", approvalRule(t, a.matchEnv, object{"mode": "PERSON", "personKey": "m3"}), 200)
	sample := &registeredExecution{takeoverSample: a, ready: a.in}
	// 先撤原经办权限，验证接手重送及批准链。
	sample.revokeEntry0016(t)
	got := approvalConfirm(t, a.officer, a.in)
	asset0015(t, a.approvalEnv, a.docket)
	sent := approvalConfirm(t, a.checker, approvalAction(got, "SUBMIT"))
	a.checker.call(t, approvalPath+"preview", approvalAction(sent, "APPROVE"), 403)
	completeView0015(t, a.approvalEnv, "approval_agent")
	sample.ready = approvalConfirm(t, a.officer, approvalAction(sent, "APPROVE"))
	sample.prepareResubmitted16(t, a, grant)
	sample.before = db.HcmRevision.GetX(ctx, db.HcmPerDocket.GetX(ctx, a.docket.ID).RevisionID)
	return sample
}

// prepareResubmitted16 配置重送获批后的独立执行人及实际到岗依据。
func (a *registeredExecution) prepareResubmitted16(t *testing.T, x *takeoverSample, grant *ent.HcmDirectGrant) {
	t.Helper()
	if x.executionOwner(t) == float64(grant.UserID) {
		a.officer = x.checker
		perDirect(t, x.fixture, x.account, "execute")
	} else {
		perDirect(t, x.fixture, float64(grant.UserID), "execute")
	}
	reasonVault0016(t, a.officer)
	a.spec = arrivalSpec16(t, x.approvalEnv)
}

// TestPER0016DisabledResubmitted 重送获批后接手人停用，独立到岗人可按原批准办理。
func TestPER0016DisabledResubmitted(t *testing.T) {
	// 两种动作共用同一停用事实，分别核对实际到岗与未到岗。
	for _, action := range []string{"DISPATCH", "NO_SHOW"} {
		t.Run(action, func(t *testing.T) {
			a := resubmittedArrival16(t)
			// 只停用当前实办账号，独立到岗人的权限保持不变。
			db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
			db.User.UpdateOneID(uint32(a.executionOwner(t))).SetStatus("DISABLED").ExecX(ctx)
			if action == "NO_SHOW" {
				a.spec["arrivalState"] = "CANCELLED"
				authorizeOnboard(t, a.approvalEnv, a.spec)
				if approvalConfirm(t, a.officer, cancel0017(a.ready, action))["execution"] != "TERMINATED" {
					t.Fatal("接手人停用误阻未入职确认")
				}
				return
			}
			// 实际到岗仍由独立核对人展示和确认。
			authorizeOnboard(t, a.approvalEnv, a.spec)
			a.inspectOther16(t)
			a.applyOnce16(t)
		})
	}
}
