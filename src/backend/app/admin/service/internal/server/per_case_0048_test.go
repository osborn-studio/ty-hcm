// 跨公司调入沿用第 5 批的实际预约、实占和发号，只补双侧原单的失效边界。
package server_test

import (
	"testing"
	"time"

	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmdirectgrant"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperseat"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmtask"
	"go-wind-admin/app/admin/service/internal/data/ent/user"
	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/pkg/entgo/viewer"
)

// move48 包含真实原工作、审批池、已核准的接收岗位和独立执行人。
type move48 struct {
	*transferEnv
	d       *ent.HcmPerDocket // 当前原单
	p       *ent.HcmPerPerson // 被调员工
	sent    object            // 已送审的修订
	officer *fixture          // 两侧有权的独立执行人
}

// submitted48 复用 0033 的到岗样本、公司主号、岗位与两侧在办断言。
func submitted48(t *testing.T) *move48 {
	t.Helper()
	a := transferSetup(t, true)
	operator := a.recoveryAgent(t)
	operator = perLoginHTTP(t, a.fixture, operator.login)
	a.allowPeriod(t, "", "")
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	g := db.HcmDirectGrant.Query().Where(hcmdirectgrant.ItemID("per.roster"), hcmdirectgrant.RevokedAtIsNil()).OnlyX(ctx)
	a.exitLink(t, "DIRECT_GRANT", g.ID)
	draft := a.reader.call(t, transferPath+"create", a.source(t, "co2", a.day), 200)
	seedMatrix12(t, a.approvalEnv, "co2")
	// 原单及目标公司的号段、组织、岗位与额度。
	p := db.HcmPerPerson.Query().OnlyX(ctx)
	d := docket0015(t, a.approvalEnv, "transfer", p.PersonKey)
	d = db.HcmPerDocket.UpdateOne(d).SetOtherOrgID(4002).SetPersonID(p.ID).AddVersion(1).SaveX(ctx)
	series0037(t, a.approvalEnv, db.HcmRevision.GetX(ctx, d.RevisionID), "co2")
	receiving0033(t, a)
	originalUse0033(t, a.termEnv)
	sent := approvalConfirm(t, a.reader, approvalAction(draft, "SUBMIT"))
	a.transferSlots0033(t, d, p)
	return &move48{a, d, p, sent, operator}
}

// untouched48 任一侧失败，源工作、实占、工号和目标预约一起保留。
func (a *move48) untouched48(t *testing.T) {
	t.Helper()
	a.transferSlots0033(t, a.d, a.p)
	ctx, db := viewer.NewSystemViewerContext(t.Context()), a.db.Client
	link := db.HcmPerAccessLink.Query().OnlyX(ctx)
	if link.EndedAt != nil || db.HcmDirectGrant.GetX(ctx, link.GrantRowID).RevokedAt != nil {
		t.Fatal("跨公司回滚未保留原授权")
	}
	j := db.HcmPerEmployment.Query().OnlyX(ctx)
	seg := db.HcmPerSegment.Query().OnlyX(ctx)
	old := db.HcmPerSeat.Query().Where(hcmperseat.State("USED")).OnlyX(ctx)
	next := db.HcmPerSeat.Query().Where(hcmperseat.State("HELD")).OnlyX(ctx)
	if j.ExitRef != nil || j.ValidUntil != nil || seg.ValidUntil != nil || old.ValidUntil != nil || next.SegmentID != nil || next.RevisionID != a.d.RevisionID || db.HcmPerNumberHold.Query().OnlyX(ctx).State == "USED" {
		t.Fatal("失效的跨公司单已改变原工作或提前兑现接收侧")
	}
}

// TestPER0048ReceiveVersion 送审后目标公司调整当店资料版本，交接失败不得开下一步。
func TestPER0048ReceiveVersion(t *testing.T) {
	a := submitted48(t)
	(matrixRecord12{4002, "INDEPENDENT", per.InitialFieldMatrix()}).saveFor(t, a.approvalEnv, "co2")
	a.checker.call(t, approvalPath+"preview", approvalAction(a.sent, "APPROVE"), 409)
	a.untouched48(t)
	ctx, db := viewer.NewSystemViewerContext(t.Context()), a.db.Client
	if db.HcmTask.Query().Where(hcmtask.RevisionID(a.d.RevisionID)).OnlyX(ctx).State != "OPEN" {
		t.Fatal("失效后仍完成接收")
	}
}

// TestPER0048DispatchVersion 批准后原公司资料换版，实际确认不得沿用原批准。
func TestPER0048DispatchVersion(t *testing.T) {
	a := submitted48(t)
	received := a.receiveMove0033(t, a.d, a.p, a.sent)
	ready := approvalConfirm(t, a.checker, approvalAction(received, "APPROVE"))
	(matrixRecord12{0, "INDEPENDENT", per.InitialFieldMatrix()}).saveFor(t, a.approvalEnv, "co1")
	a.officer.call(t, approvalPath+"preview", entryAction(ready, "DISPATCH"), 409)
	a.untouched48(t)
}

// TestPER0048LostAuthority 接收后原经办失去调入方授权，另一人持有的终审权不能代替。
func TestPER0048LostAuthority(t *testing.T) {
	a := submitted48(t)
	received := a.receiveMove0033(t, a.d, a.p, a.sent)
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	g := db.HcmDirectGrant.Query().Where(hcmdirectgrant.ItemID("per.transfer"), hcmdirectgrant.ObjectID("b"), hcmdirectgrant.RevokedAtIsNil()).OnlyX(ctx)
	q := directRequest(t, a.fixture, a.userID, "REVOKE")
	q["recordId"], q["recordVersion"] = g.ID, g.Version
	directCommit(t, a.fixture, q)
	a.checker.call(t, approvalPath+"preview", approvalAction(received, "APPROVE"), 403)
	a.untouched48(t)
}

// TestPER0048BothLocks 终审前新增锁定分别作用于两侧公司，不允许单侧批准。
func TestPER0048BothLocks(t *testing.T) {
	a := submitted48(t)
	received := a.receiveMove0033(t, a.d, a.p, a.sent)
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	row := db.HcmRevision.GetX(ctx, a.d.RevisionID)
	lock := a.lock48(t, row, "co1")
	a.checker.call(t, approvalPath+"preview", approvalAction(received, "APPROVE"), 409)
	a.untouched48(t)
	// 原锁撤销后只保留接收公司锁，不改变原件或经办。
	db.HcmPerPeriodLock.UpdateOne(lock).SetRevokedAt(time.Now().UTC()).AddVersion(1).ExecX(ctx)
	a.lock48(t, row, "co2")
	a.checker.call(t, approvalPath+"preview", approvalAction(received, "APPROVE"), 409)
	a.untouched48(t)
}

// lock48 由原经办以外的独立授权人签认，单侧核准不能替代另一侧。
func (a *move48) lock48(t *testing.T, row *ent.HcmRevision, company string) *ent.HcmPerPeriodLock {
	t.Helper()
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	actor := db.HcmDirectGrant.Query().Where(hcmdirectgrant.ItemID("per.transfer_execute"), hcmdirectgrant.ObjectID("a")).OnlyX(ctx)
	when := time.Now().UTC().Add(-time.Second)
	raw, sum := digestSpec(t, object{"bookId": "1", "company": company, "business": "TRANSFER", "from": a.day.Format(time.DateOnly)})
	p := db.HcmPerPolicy.Create().SetTenantID(1).SetKind("APPROVAL").SetPolicyKey("lock-" + company).SetRevisionNo(1).SetApprovalRef("move-lock").
		SetValidFrom(a.day).SetSpec(raw).SetDigest(sum).SetState("REQUESTED").SetMakerBindingID(row.OwnerBindingID).SaveX(ctx)
	db.HcmPerPolicy.UpdateOne(p).SetState("CONFIRMED").SetCheckerBindingID(actor.BindingID).SetDecisionAt(when).AddVersion(1).ExecX(ctx)
	return db.HcmPerPeriodLock.Create().SetTenantID(1).SetBookID(1).SetCompanyKey(company).SetBusinessCode("TRANSFER").
		SetPolicyID(p.ID).SetActivatedAt(when).SetProofKey("move-lock").SetValidFrom(a.day).SetValidUntil(a.day.AddDate(0, 0, 1)).SaveX(ctx)
}

// TestPER0048RealRollback 在正式落库末端注入审计故障，外部待核时双方都不能改变。
func TestPER0048RealRollback(t *testing.T) {
	a := submitted48(t)
	received := a.receiveMove0033(t, a.d, a.p, a.sent)
	ready := approvalConfirm(t, a.checker, approvalAction(received, "APPROVE"))
	fail := failOnboardAudit(a.approvalEnv)
	out := approvalConfirm(t, a.officer, entryAction(ready, "DISPATCH"))
	if !fail.Load() || out["execution"] != "CHECKING" {
		t.Fatal("未按原号进入待核")
	}
	a.untouched48(t)
}

// TestPER0048InvalidRelation 外部批准件仍要按共享的用工关系目录核验。
func TestPER0048InvalidRelation(t *testing.T) {
	a := transferSetup(t, true)
	a.allowPeriod(t, "", "")
	target := a.destination("co2")
	target["relation"] = "OTHER"
	q := (storeRoute15{"TRANSFER", false}).source(t, a, target)
	a.policy(t, "APPROVAL", "occ2", object{"bookId": "1", "company": "co2", "store": "4002", "sourceKey": q["sourceKey"], "sourceVersion": "1",
		"segmentNo": "segment-02", "arrivalDate": q["effectiveOn"], "quota": "quota2", "unit": "unit2", "share": "share1", "amount": "1", "reserve": true})
	a.reader.call(t, transferPath+"create", q, 409)
	a.checkCounts(t, 1, 0)
}

// TestPER0048CloseAccess 仅原工作提供的授权最终结束，不能自动复制到调入工作。
func TestPER0048CloseAccess(t *testing.T) {
	a := submitted48(t)
	received := a.receiveMove0033(t, a.d, a.p, a.sent)
	executeMove0033(t, a.transferEnv, received, a.officer)
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	r := db.HcmPerAccessLink.Query().OnlyX(ctx)
	grant := db.HcmDirectGrant.GetX(ctx, r.GrantRowID)
	if r.EndedAt == nil || grant.RevokedAt == nil || r.Version != 2 || grant.RevokeReason == nil {
		t.Fatal("旧工作授权未随调入清退")
	}
}

// TestPER0048Registered 核准目标与原工作号直接建真实原单，不用测试夹具代登记。
func TestPER0048Registered(t *testing.T) {
	a := registeredSetup48(t)
	officer := a.recoveryAgent(t)
	cutover18(t, a.approvalEnv)
	officer = perLoginHTTP(t, a.fixture, officer.login)
	a.allowPeriod(t, "", "")
	a.seedTransferPay48(t, moveAfterCut44(t, a.reader, a.checker, officer).Reader(1, "SALARY", 1))
	seedMatrix12(t, a.approvalEnv, "co2")
	installPool0015(t, a.fixture)
	// 切换后不预置调入整单，当前工作、权限和两侧版本仍须锁内重查。
	target := a.destination("co2")
	q := a.paidInput48(t, target, "co2")
	draft := a.reader.call(t, movePath44, q, 200)
	if a.reader.call(t, movePath44, q, 200)["caseId"] != draft["caseId"] {
		t.Fatal("同一调入原单重复建立")
	}
	a.checkMove44(t)
	a.applyRegistered48(t, draft, officer)
}

// registeredSetup48 切换后新调入须有双人核准政策规则，按新入口发布当日调动规则。
func registeredSetup48(t *testing.T) *transferEnv {
	t.Helper()
	catalog := func(items []object) []object { return policyActions11(transferItems(items)) }
	x := approvalAt(t, catalog, "4001")
	db, ctx := x.db.Client, viewer.NewSystemViewerContext(t.Context())
	now := time.Now().UTC()
	day := time.Date(now.Year(), now.Month()-1, 16, 0, 0, 0, 0, time.UTC)
	a := &transferEnv{termEnv: &termEnv{x, day, "", readerID48(t, x)}}
	a.history(t)
	priorRosterSample(t, x, day.AddDate(0, 0, -15))
	a.job = db.HcmPerEmployment.Query().OnlyX(ctx).EmploymentNo
	a.receivingOrg(t)
	a.registeredRights48(t)
	return a
}

// readerID48 取本用例经办账号编号。
func readerID48(t *testing.T, x *approvalEnv) uint32 {
	t.Helper()
	ctx := viewer.NewSystemViewerContext(t.Context())
	return uint32(x.db.Client.User.Query().Where(user.Username(x.reader.login["username"].(string))).OnlyIDX(ctx))
}

// registeredRights48 授予调动与配置独立权限，并发布双人核准的调动政策规则。
func (a *transferEnv) registeredRights48(t *testing.T) {
	t.Helper()
	a.transferGrant(t, a.userID, "transfer", "a")
	a.transferGrant(t, a.userID, "roster", "a")
	a.grant = a.transferGrant(t, a.userID, "transfer", "b")
	for _, store := range []string{"a", "b"} {
		a.transferGrant(t, a.account, "transfer_approve", store)
	}
	// 接收步骤由实际接收店资格核验，配置和规则核准分别授予独立动作。
	a.transferGrant(t, a.account, "transfer_receive", "b")
	perDirect(t, a.fixture, a.userID, per.ConfigLoad)
	perDirect(t, a.fixture, a.account, per.ConfigConfirm)
	d := a.routeConfig11(t, "transfer", routeSteps11("m2"))
	a.confirmDraft11(t, configActor11(t, a.reader), configActor11(t, a.checker), d)
}

// applyRegistered48 直接原单仍走 0033 的受理、预约和实际执行。
func (a *transferEnv) applyRegistered48(t *testing.T, draft object, officer *fixture) {
	t.Helper()
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	d := db.HcmPerDocket.Query().OnlyX(ctx)
	if d.OtherOrgID == nil || *d.OtherOrgID != 4002 {
		t.Fatal("未登记接收店")
	}
	p := db.HcmPerPerson.Query().OnlyX(ctx)
	// 复用既有的号段和两侧占用，无需另立执行入口。
	series0037(t, a.approvalEnv, db.HcmRevision.GetX(ctx, d.RevisionID), "co2")
	originalUse0033(t, a.termEnv)
	sent := approvalConfirm(t, a.reader, approvalAction(draft, "SUBMIT"))
	a.transferSlots0033(t, d, p)
	received := a.receiveMove0033(t, d, p, sent)
	executeMove0033(t, a, received, officer)
	a.assertSteps15(t, d.RevisionID, []string{"receive", "approve"})
}
