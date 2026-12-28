// 真实审批入口和独立连接验证接手、撤权和办理代次，不依赖生产人员。
package server_test

import (
	"crypto/rand"
	"fmt"
	"maps"
	"strings"
	"testing"
	"time"

	"go-wind-admin/app/admin/service/internal/cleanup"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmcommand"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmdirectgrant"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmevent"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmflowrule"
	"go-wind-admin/app/admin/service/internal/perstore"
	"go-wind-admin/pkg/entgo/viewer"
)

// takeoverItems 单独配置指派权，不能从审批权推定。
func takeoverItems(items []object) []object {
	items[0]["objects"].([]object)[0]["key"] = "4001"
	items[0]["objects"].([]object)[1]["key"] = "4002"
	items = approvalItems(items)
	proxy := object{"fields": entryFields0037("write"), "states": []string{"VERIFY", "FILL", "SUPPLEMENT", "RETURNED"}}
	items = append(items, object{"id": "per.proxyFill", "resource": "personnel", "action": "proxyFill", "name": "代录", "objects": items[0]["objects"], "profile": proxy})
	fields := object{"staffNo": []string{"read"}, "arrivalDate": []string{"read"}}
	profile := object{"flow": "confirm", "node": "takeover", "states": []string{"DRAFT", "APPROVED", "PENDING", "RETURNED"}, "fields": fields}
	check := object{"flow": "review", "node": "name", "states": []string{"VERIFY"}, "fields": object{"name": []string{"read"}, "identity.number": []string{"read"}, "identity.photo": []string{"original"}}}
	return append(items, object{"id": "per.takeover", "resource": "personnel", "action": "takeover", "name": "指派经办", "objects": items[0]["objects"], "profile": profile},
		object{"id": "per.checkName", "resource": "personnel", "action": "checkName", "objects": items[0]["objects"], "name": "核对同名", "profile": check})
}

// takeoverSample 使用不同自然人承担创建、指派和接手。
type takeoverSample struct {
	*approvalEnv                   // 现有审批场景。
	officer      *fixture          // 独立处置人。
	docket       *ent.HcmPerDocket // 原办理上下文。
	before       *ent.HcmRevision  // 原修订。
	in           object            // 当前预览。
}

// takeoverFixture 预置 0014 提供的原单和办理记录，材料实际从上传接口写入。
func takeoverFixture(t *testing.T) *takeoverSample {
	t.Helper()
	return takeoverFixtureItems(t, takeoverItems)
}

// takeoverFixtureItems 仅需要原件核看的正例扩展审批资料目录。
func takeoverFixtureItems(t *testing.T, catalog func([]object) []object) *takeoverSample {
	t.Helper()
	a := unsealedTakeover0016(t, catalog)
	reasonVault0016(t, a.officer)
	return a
}

// unsealedTakeover0016 按正式启动状态准备原单，允许办理的用例再注入测试密钥。
func unsealedTakeover0016(t *testing.T, catalog func([]object) []object) *takeoverSample {
	t.Helper()
	a := approvalAt(t, catalog, "4001")
	officer := a.approvalAgent(t, "takeover")
	perDirect(t, a.fixture, a.account, "entry")
	onboardFixture(t, a)
	saved := a.completeEntry(t, true)
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	r := db.HcmRevision.Query().OnlyX(ctx)
	next := db.HcmDirectGrant.Query().Where(hcmdirectgrant.ItemID("per.approve")).OnlyX(ctx)
	// 预览绑定办理版本，不把账号或姓名当作成员标识。
	q := approvalAction(saved, "TAKEOVER")
	q["takeoverMemberId"], q["reason"] = next.MembershipID, "原经办失去门店范围"
	seedDocket0016(t, a, r)
	return &takeoverSample{a, officer, db.HcmPerDocket.Query().OnlyX(ctx), r, q}
}

// seedDocket0016 本人填写材料和核验清单须原样保留。
func seedDocket0016(t *testing.T, a *approvalEnv, r *ent.HcmRevision) *ent.HcmPerDocket {
	t.Helper()
	return seedCompanyDocket16(t, a, r, "co1")
}

// seedCompanyDocket16 使用核准来源的公司创建入职原单。
func seedCompanyDocket16(t *testing.T, a *approvalEnv, r *ent.HcmRevision, company string) *ent.HcmPerDocket {
	t.Helper()
	ctx := viewer.NewSystemViewerContext(t.Context())
	tx, err := a.db.Client.Tx(ctx)
	ensure(t, err)
	defer cleanup.Finish(tx.Rollback)
	d := tx.HcmPerDocket.Create().SetTenantID(1).SetBookID(1).SetCaseID(r.CaseID).SetRootCaseID(r.CaseID).SetRevisionID(r.ID).
		SetKind("ENTRY").SetSubjectKey("registered").SetCompanyKey(company).SetOrgID(4001).SetOwnerMember(r.OwnerMemberID).
		SetOwnerBindingID(r.OwnerBindingID).SetStage("VERIFY").SetFillMode("SELF").SetWriterRef("employee").SetFillEpoch(1).
		SetAllowedFields([]byte(`["name"]`)).SetBasisDigest("registration").SetForm([]byte(`{"front":"asset"}`)).SaveX(ctx)
	ensure(t, perstore.ReserveDocket(ctx, tx, d))
	ensure(t, tx.Commit())
	return d.Unwrap()
}

// revokeEntry0016 仅撤销原门店经办权，保留账号本身。
func (a *takeoverSample) revokeEntry0016(t *testing.T) {
	t.Helper()
	g := a.db.Client.HcmDirectGrant.Query().Where(hcmdirectgrant.MembershipID(a.docket.OwnerMember), hcmdirectgrant.ItemID("per.entry")).OnlyX(viewer.NewSystemViewerContext(t.Context()))
	q := directRequest(t, a.fixture, float64(g.UserID), "REVOKE")
	q["recordId"], q["recordVersion"] = g.ID, g.Version
	directCommit(t, a.fixture, q)
}

// TestPER0016TakeoverRace 原经办合格时拒绝，失权后两个独立请求只能有一个生效。
func TestPER0016TakeoverRace(t *testing.T) {
	a := takeoverFixture(t)
	a.officer.call(t, approvalPath+"preview", a.in, 403)
	a.revokeEntry0016(t)
	a.checker.call(t, approvalPath+"preview", a.in, 403)
	q := pendingAction(t, a.officer, a.in)
	other := maps.Clone(q)
	other["requestId"] = rand.Text()
	// 复用两个回环连接的竞争测试。
	pair := *a.approvalEnv
	pair.http = a.officer.http
	pair.reader, pair.checker = a.officer, a.officer
	pair.compete(t, q, other)
	a.checkTakeover(t)
}

// checkTakeover 核对整组关联、回执重放、材料与旧修订。
func (a *takeoverSample) checkTakeover(t *testing.T) {
	t.Helper()
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	d := db.HcmPerDocket.Query().OnlyX(ctx)
	r := db.HcmRevision.Query().OnlyX(ctx)
	h := db.HcmPerInvolvement.Query().OnlyX(ctx)
	if h.ReasonRef == nil || db.HcmPerSecret.GetX(ctx, *h.ReasonRef).Cipher == nil {
		t.Fatal("指派说明未密封关联参与人")
	}
	if d.OwnerMember != a.in["takeoverMemberId"] || d.OwnerBindingID != h.RoleBindingID || d.OwnerEpoch != 2 || d.FillEpoch != 2 || d.Version != 2 || *d.WriterRef != "employee" {
		t.Fatal("接手未唯一升代或转走本人填写权")
	}
	// 旧材料和办理记录不变，指派人与新经办人分列。
	if h.MemberID == d.OwnerMember || r.OwnerBindingID != a.before.OwnerBindingID || string(r.Payload) != string(a.before.Payload) || string(d.Form) != string(a.docket.Form) || db.HcmFileRef.Query().CountX(ctx) != 1 {
		t.Fatalf("接手后指派与经办相同=%t 原经办变化=%t 载荷变化=%t 表单变化=%t 引用数=%d", h.MemberID == d.OwnerMember, r.OwnerBindingID != a.before.OwnerBindingID, string(r.Payload) != string(a.before.Payload), string(d.Form) != string(a.docket.Form), db.HcmFileRef.Query().CountX(ctx))
	}
	a.checkTakeoverReplay(t)
}

// checkTakeoverReplay 回读同一请求，核对原事件仍唯一且没有二次升代。
func (a *takeoverSample) checkTakeoverReplay(t *testing.T) {
	t.Helper()
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	c := db.HcmCommand.Query().Where(hcmcommand.ActionCode("PER_TAKEOVER")).OnlyX(ctx)
	db.HcmEvent.Query().Where(hcmevent.CommandID(c.ID)).OnlyX(ctx)
	a.in["requestId"] = c.RequestKey
	a.officer.call(t, approvalPath+"change", a.in, 200)
	if db.HcmPerDocket.GetX(ctx, a.docket.ID).Version != a.docket.Version+1 {
		t.Fatal("重试重复升代")
	}
}

// TestPER0016Revoke 原人重新获权后，也不能从旧链接下载、再读或丢弃已转交的草稿。
func TestPER0016Revoke(t *testing.T) {
	a := takeoverFixture(t)
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	g := db.HcmDirectGrant.Query().Where(hcmdirectgrant.MembershipID(a.docket.OwnerMember), hcmdirectgrant.ItemID("per.entry")).OnlyX(ctx)
	perDirect(t, a.fixture, float64(g.UserID), "download")
	saved := a.owned(t)
	link := object{"target": draftTarget(saved), "material": saved["materials"].([]any)[0]}
	a.reader.call(t, draftPath+"download", link, 200)
	a.revokeEntry0016(t)
	q := pendingAction(t, a.officer, a.in)
	a.rollback(t, q)
	a.officer.call(t, approvalPath+"change", q, 200)
	// 旧页签即使补还原范围也不能跨办理代次。
	perDirect(t, a.fixture, float64(g.UserID), "entry")
	a.reader.call(t, draftPath+"download", link, 404)
	a.reader.call(t, draftPath+"read", draftTarget(saved), 404)
}

// owned 回读创建人仍可操作的原件。
func (a *takeoverSample) owned(t *testing.T) object {
	t.Helper()
	q := matchRequest()
	q["revisionId"], q["revisionNo"], q["expectedVersion"] = fmt.Sprint(a.before.ID), "1", fmt.Sprint(a.before.Version)
	return a.reader.call(t, draftPath+"read", q, 200)
}

// rollback 原单、受理和新参与人必须与事件同成败。
func (a *takeoverSample) rollback(t *testing.T, q object) {
	t.Helper()
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	rejectPER0010Event(db)
	a.officer.call(t, approvalPath+"change", q, 503)
	if db.HcmPerDocket.Query().OnlyX(ctx).OwnerEpoch != 1 || db.HcmPerInvolvement.Query().ExistX(ctx) || db.HcmCommand.Query().Where(hcmcommand.ActionCode("PER_TAKEOVER")).ExistX(ctx) {
		t.Fatal("事件失败后留下办理权或命令")
	}
}

// TestPER0016Approved 已批准人员不能接手，其他人接核实职责不重置批准或查验。
func TestPER0016Approved(t *testing.T) {
	a := approvalAt(t, takeoverItems, "4001")
	officer := a.approvalAgent(t, "takeover", "entry")
	reasonVault0016(t, officer)
	perDirect(t, a.fixture, a.account, "entry")
	onboardFixture(t, a)
	out := executionReady(t, a)
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	r := db.HcmRevision.Query().OnlyX(ctx)
	d := seedDocket0016(t, a, r)
	db.HcmPerDocket.UpdateOne(d).SetStage("ARRIVAL").SetFillMode("PROXY").SetWriterRef("frozen").ExecX(ctx)
	// 已批准人不得接手核实。
	sample := &takeoverSample{approvalEnv: a, officer: officer, docket: d, before: r}
	sample.revokeEntry0016(t)
	q := approvalAction(out, "TAKEOVER")
	q["reason"], q["takeoverMemberId"] = "原人已失权", db.HcmDirectGrant.Query().Where(hcmdirectgrant.ItemID("per.approve")).OnlyX(ctx).MembershipID
	officer.call(t, approvalPath+"preview", q, 403)
	sample.checkApproved(t, q)
}

// checkApproved 接手不改执行指令、待到岗核实的原代录证据或批准摘要。
func (a *takeoverSample) checkApproved(t *testing.T, q object) {
	t.Helper()
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	q["takeoverMemberId"] = db.HcmDirectGrant.Query().Where(hcmdirectgrant.ItemID("per.takeover")).OnlyX(ctx).MembershipID
	approvalConfirm(t, a.officer, q)
	d := db.HcmPerDocket.Query().OnlyX(ctx)
	e := db.HcmExecution.Query().OnlyX(ctx)
	r := db.HcmRevision.GetX(ctx, a.before.ID)
	if *d.WriterRef != "frozen" || d.Stage != "ARRIVAL" || e.InitiatorBindingID != a.before.OwnerBindingID || e.Version != 1 || e.State != "READY" || string(r.Snapshot) != string(a.before.Snapshot) {
		t.Fatal("待到岗移交继承查验或改变原批准")
	}
}

// TestPER0016SameName 接手方曾核对同名，旧代逐份失效并重派全组。
func TestPER0016SameName(t *testing.T) {
	a := takeoverFixture(t)
	a.revokeEntry0016(t)
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	reviewer := db.HcmDirectGrant.Query().Where(hcmdirectgrant.ItemID("per.takeover")).OnlyX(ctx)
	perDirect(t, a.fixture, float64(reviewer.UserID), "checkName")
	a.call(t, approvalPath+"publish", approvalRule(t, a.matchEnv, object{"mode": "PERSON", "personKey": "m2"}), 200)
	a.nameRow(t, "P0008")
	a.nameRow(t, "P0009")
	approvalConfirm(t, a.officer, a.in)
	d := db.HcmPerDocket.Query().OnlyX(ctx)
	if d.MatchEpoch != 2 || db.HcmPerReview.Query().CountX(ctx) != 4 || db.HcmPerTaskPool.Query().CountX(ctx) != 4 {
		t.Fatal("未保留原同名记录或未整组换代")
	}
	a.checkNames(t, reviewer.MembershipID)
}

// nameRow 候选按真实档案和当前修订关联，旧核准凭据不能在接手后生效。
func (a *takeoverSample) nameRow(t *testing.T, no string) {
	t.Helper()
	p := a.nameCandidate(t, no)
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	old := db.HcmDirectGrant.Query().Where(hcmdirectgrant.ItemID("per.approve"), hcmdirectgrant.MembershipID(a.in["takeoverMemberId"].(int64))).OnlyX(ctx)
	cmd := db.HcmCommand.Query().Where(hcmcommand.ActionCode("PER_DRAFT_CREATE")).OnlyX(ctx)
	d := a.docket
	r := db.HcmPerReview.Create().SetTenantID(1).SetBookID(1).SetRevisionID(d.RevisionID).SetCandidateID(p.ID).SetObjectKey(no).
		SetMemberID(d.OwnerMember).SetBindingID(d.OwnerBindingID).SetActorKey("m1").SetCommandID(cmd.ID).SetGeneration(1).
		SetKind("NAME").SetMatchEpoch(1).SetSetDigest("group").SetBasisDigest("verified").SetState("COMPLETED").SetVerdict("DISTINCT").
		SetCheckActorKey("m2").SetCheckMemberID(old.MembershipID).SetCheckBindingID(old.BindingID).SetCheckCommandID(cmd.ID).SaveX(ctx)
	db.HcmPerTaskPool.Create().SetTenantID(1).SetBookID(1).SetGeneration(1).SetReviewID(r.ID).SetMemberID(old.MembershipID).
		SetBindingID(old.BindingID).SetActorKey("m2").SetSourceKey("old").SetBasisDigest("old").ExecX(ctx)
}

// checkNames 原判定留存，失效来源不再可见，新代不得沿用结论。
func (a *takeoverSample) checkNames(t *testing.T, reviewer int64) {
	t.Helper()
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	for _, r := range db.HcmPerReview.Query().AllX(ctx) {
		if r.Generation == 1 && (r.State != "INVALID" || r.Verdict == nil) || r.Generation == 2 && (r.State != "PENDING" || r.Verdict != nil || *r.MatchEpoch != 2) {
			t.Fatal("新旧核查结论混用")
		}
	}
	for _, p := range db.HcmPerTaskPool.Query().AllX(ctx) {
		if p.Generation == 1 && p.ClosedAt == nil || p.Generation == 2 && (p.MemberID != reviewer || p.ClosedAt != nil) {
			t.Fatal("新核查派给经办或旧池未关")
		}
	}
}

// nameCandidate 同名候选使用单独核准来源，与待接手原单没有归属关系。
func (a *takeoverSample) nameCandidate(t *testing.T, no string) *ent.HcmPerPerson {
	t.Helper()
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	tx, err := db.Tx(ctx)
	ensure(t, err)
	defer cleanup.Finish(tx.Rollback)
	c := tx.HcmCase.Create().SetTenantID(1).SetBookID(1).SetObjectKey(no).SetBusinessCode("PER").SetCompanyKey("co1").SaveX(ctx)
	rev := approvedRow(t, tx, c, tx.HcmFlowRule.Query().Where(hcmflowrule.BusinessCode("PER")).OnlyX(ctx))
	ensure(t, tx.Commit())
	return db.HcmPerPerson.Create().SetTenantID(1).SetOriginBookID(1).SetRevisionID(rev.ID).SetPersonKey("key-" + no).SetPersonNo(no).
		SetDisplayName("合成员工").SetState("ACTIVE").SetProofRef("origin").SaveX(ctx)
}

// TestPER0016Submit 接手后按新提交人冻结，重送不能因最初建单人失权停在旧资格。
func TestPER0016Submit(t *testing.T) {
	a := takeoverFixtureItems(t, func(items []object) []object {
		return grantOriginal0015(takeoverItems(items))
	})
	installPool0015(t, a.fixture)
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	grant := db.HcmDirectGrant.Query().Where(hcmdirectgrant.ItemID("per.takeover")).OnlyX(ctx)
	perDirect(t, a.fixture, float64(grant.UserID), "approve")
	a.call(t, approvalPath+"publish", approvalRule(t, a.matchEnv, object{"mode": "PERSON", "personKey": "m3"}), 200)
	a.revokeEntry0016(t)
	got := approvalConfirm(t, a.officer, a.in)
	asset0015(t, a.approvalEnv, a.docket)
	a.checkTakeoverSubmit(t, got)
}

// checkTakeoverSubmit 只允许新经办重送，由独立人员亲验原件再批准。
func (a *takeoverSample) checkTakeoverSubmit(t *testing.T, got object) {
	t.Helper()
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	submitted := approvalConfirm(t, a.checker, approvalAction(got, "SUBMIT"))
	if submitted["state"] != "PENDING" {
		t.Fatal("新经办重送未生成待办")
	}
	a.checker.call(t, approvalPath+"preview", approvalAction(submitted, "APPROVE"), 403)
	completeView0015(t, a.approvalEnv, "approval_agent")
	approvalConfirm(t, a.officer, approvalAction(submitted, "APPROVE"))
	// 以新经办身份发起执行，保留原创建人及各代经办记录。
	r := db.HcmRevision.GetX(ctx, a.before.ID)
	d := db.HcmPerDocket.Query().OnlyX(ctx)
	if *r.SubmitterBindingID != d.OwnerBindingID || r.OwnerBindingID != a.before.OwnerBindingID || db.HcmExecution.Query().OnlyX(ctx).InitiatorBindingID != d.OwnerBindingID {
		t.Fatal("挪用原人身份或覆盖最初创建证据")
	}
	handler0016(t, a.approvalEnv, d)
}

// TestPER0016History 接手前经办即使恢复审批权，也不能成为原单或关联改期的候选。
func TestPER0016History(t *testing.T) {
	a := takeoverFixture(t)
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	old := db.HcmDirectGrant.Query().Where(hcmdirectgrant.ItemID("per.entry"), hcmdirectgrant.MembershipID(a.docket.OwnerMember)).OnlyX(ctx)
	perDirect(t, a.fixture, float64(old.UserID), "approve")
	creator := db.HcmPersonBinding.GetX(ctx, a.before.OwnerBindingID)
	a.call(t, approvalPath+"publish", approvalRule(t, a.matchEnv, object{"mode": "PERSON", "personKey": creator.PersonKey}), 200)
	a.revokeEntry0016(t)
	got := approvalConfirm(t, a.officer, a.in)
	perDirect(t, a.fixture, float64(old.UserID), "entry")
	// 原人不能继续操作，接手者也不能将原经办派成审批人。
	a.reader.call(t, approvalPath+"preview", approvalAction(got, "SUBMIT"), 403)
	a.checker.call(t, approvalPath+"preview", approvalAction(got, "SUBMIT"), 409)
	if db.HcmTask.Query().ExistX(ctx) {
		t.Fatal("历史经办人被指派审批")
	}
}

// TestPER0016Returned 审批中不可直接转办，退回后原件和旧意见随修订留存。
func TestPER0016Returned(t *testing.T) {
	a := approvalAt(t, func(items []object) []object {
		return grantOriginal0015(takeoverItems(items))
	}, "4001")
	officer := a.approvalAgent(t, "takeover", "entry")
	reasonVault0016(t, officer)
	onboardFixture(t, a)
	out := a.submitApproval(t)
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	r := db.HcmRevision.Query().OnlyX(ctx)
	d := seedDocket0016(t, a, r)
	installPool0015(t, a.fixture)
	sample := &takeoverSample{approvalEnv: a, officer: officer, docket: d, before: r}
	sample.revokeEntry0016(t)
	// 审批中的单据必须先合法退回，再由新经办接手。
	q := approvalAction(out, "TAKEOVER")
	q["reason"], q["takeoverMemberId"] = "原人已失权", db.HcmDirectGrant.Query().Where(hcmdirectgrant.ItemID("per.takeover")).OnlyX(ctx).MembershipID
	officer.call(t, approvalPath+"preview", q, 409)
	back := approvalAction(out, "RETURN")
	back["reason"] = "修正工号"
	fresh := approvalConfirm(t, a.checker, back)
	sample.verifyReturned(t, fresh, q)
}

// verifyReturned 只换现经办、当前待办和资格代次，不重开已结束的任务。
func (a *takeoverSample) verifyReturned(t *testing.T, fresh, q object) {
	t.Helper()
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	old := db.HcmRevision.GetX(ctx, a.before.ID)
	d := db.HcmPerDocket.Query().OnlyX(ctx)
	if d.Stage != "RETURNED" || d.RevisionID == old.ID || fresh["revisionNo"] != "2" || old.DecisionReason == nil || *old.DecisionReason != "修正工号" {
		t.Fatal("退回未保留原审批意见或未切新修订")
	}
	handler0016(t, a.approvalEnv, d)
	// 按新修订接手，原材料与新待办都须保持可查。
	take := approvalAction(fresh, "TAKEOVER")
	take["reason"], take["takeoverMemberId"] = q["reason"], q["takeoverMemberId"]
	got := approvalConfirm(t, a.officer, take)
	d = db.HcmPerDocket.Query().OnlyX(ctx)
	desk := a.officer.call(t, approvalPath+"desk", object{"tab": "mine"}, 200)
	if sizeOf(desk["items"]) != 1 || db.HcmFileRef.Query().CountX(ctx) != 2 {
		t.Fatal("退回接手未保留新旧材料或未交接待办")
	}
	asset0015(t, a.approvalEnv, d)
	submitted := approvalConfirm(t, a.officer, approvalAction(got, "SUBMIT"))
	completeView0015(t, a.approvalEnv, "independent_checker")
	approvalConfirm(t, a.checker, approvalAction(submitted, "APPROVE"))
}

// TestPER0016ReopenedNames 换版不能丢失同一入职原单的核对人和候选范围。
func TestPER0016ReopenedNames(t *testing.T) {
	for _, action := range []string{"RETURN", "WITHDRAW"} {
		t.Run(action, func(t *testing.T) {
			a, submitted := submittedNames16(t)
			back, actor := approvalAction(submitted, action), a.reader
			// 退回由独立审批人操作，撤回只由原人办理。
			if action == "RETURN" {
				back["reason"], actor = "修正工号", a.officer
			}
			fresh := approvalConfirm(t, actor, back)
			a.checkLegacyNameSources16(t)
			// 已改名者只留旧证据，换版后新增的同名者补入本次两人组。
			a.nameCandidate(t, "P0010")
			a.revokeEntry0016(t)
			take := approvalAction(fresh, "TAKEOVER")
			take["reason"], take["takeoverMemberId"] = a.in["reason"], a.in["takeoverMemberId"]
			got := approvalConfirm(t, a.officer, take)
			a.checkReopenedNames16(t, got)
		})
	}
}

// checkLegacyNameSources16 旧登记没有密封材料新稿，历史候选只作回避和重派依据。
func (a *takeoverSample) checkLegacyNameSources16(t *testing.T) {
	t.Helper()
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	d := db.HcmPerDocket.Query().OnlyX(ctx)
	if d.RevisionID == a.before.ID || d.MatchEpoch != a.docket.MatchEpoch {
		t.Fatal("未重开原单或在接手重查前消耗了旧登记的核对代次")
	}
	// 新稿必须封闭旧核对人的来源，实际重派后仍由 checkNames 核对新旧两代。
	for _, pool := range db.HcmPerTaskPool.Query().AllX(ctx) {
		if pool.ReviewID != nil && pool.ClosedAt == nil {
			t.Fatal("换稿后旧核对来源仍可用")
		}
	}
}

// submittedNames16 甲经办，已送审的历史单保有缺凭据的旧组，丙有退回和独立重核权。
func submittedNames16(t *testing.T) (*takeoverSample, object) {
	t.Helper()
	a := takeoverFixtureItems(t, func(items []object) []object { return grantOriginal0015(takeoverItems(items)) })
	installPool0015(t, a.fixture)
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	grant := db.HcmDirectGrant.Query().Where(hcmdirectgrant.ItemID("per.takeover")).OnlyX(ctx)
	// 本次审批人和接手人分离。
	for _, action := range []string{"approve", "return", "checkName"} {
		perDirect(t, a.fixture, float64(grant.UserID), action)
	}
	a.call(t, approvalPath+"publish", approvalRule(t, a.matchEnv, object{"mode": "PERSON", "personKey": "m3"}), 200)
	asset0015(t, a.approvalEnv, a.docket)
	sent := approvalConfirm(t, a.reader, approvalAction(a.inForSubmit16(), "SUBMIT"))
	// 复现旧系统已在审的残缺记录，不能依赖当前送审入口放过无凭据结论。
	a.nameRow(t, "P0008")
	a.nameRow(t, "P0009")
	a.distinctSource16(t)
	return a, sent
}

// TestPER0016OldNameProof 历史单的原件核看完成也不能以无逐项凭据的异人记录批准。
func TestPER0016OldNameProof(t *testing.T) {
	a, sent := submittedNames16(t)
	completeView0015(t, a.approvalEnv, "approval_agent")
	a.officer.call(t, approvalPath+"preview", approvalAction(sent, "APPROVE"), 409)
}

// distinctSource16 同名组中一人已改名，另一人同时具备旧来源的有效独立异人核准。
func (a *takeoverSample) distinctSource16(t *testing.T) {
	t.Helper()
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	people := db.HcmPerPerson.Query().Order(ent.Asc("id")).AllX(ctx)
	db.HcmPerPerson.UpdateOne(people[1]).SetDisplayName("合成新姓名").ExecX(ctx)
	p := people[0]
	// 合成建档快照与本例的真实门店一致，受控标记与本次来源不同。
	_, sum := digestSpec(t, sourceRow())
	snap, _ := digestSpec(t, object{"fileDigest": sum, "sourceKey": p.PersonNo, "sourceVersion": "1", "store": a.store, "company": "co1"})
	db.HcmRevision.UpdateOneID(p.RevisionID).SetSnapshot(snap).ExecX(ctx)
	db.HcmPerIdentifier.Create().SetTenantID(1).SetOriginBookID(1).SetRevisionID(p.RevisionID).SetPersonID(p.ID).
		SetKind("VERIFIED").SetNamespace("test").SetSourceKey("verify").SetValueKey(strings.Repeat("d", 64)).
		SetProofRef("approval").SetValidFrom(time.Now().AddDate(-1, 0, 0)).ExecX(ctx)
	a.policy(t, "APPROVAL", "distinct-row-a", object{"bookId": "1", "store": a.store, "company": "co1",
		"sourceKey": "row-a", "sourceVersion": "1", "fileDigest": sum, "reviewer": "m2", "decision": "DISTINCT",
		"candidateKey": p.PersonKey, "candidateVersion": fmt.Sprint(p.Version)})
}

// inForSubmit16 首次送审使用原稿版本，不继承接手请求字段。
func (a *takeoverSample) inForSubmit16() object {
	return object{"caseId": a.in["caseId"], "revisionNo": a.in["revisionNo"], "version": a.in["expectedVersion"]}
}

// checkReopenedNames16 已具备新稿原件，待核的整组同名仍须独立挡住重送。
func (a *takeoverSample) checkReopenedNames16(t *testing.T, got object) {
	t.Helper()
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	d := db.HcmPerDocket.Query().OnlyX(ctx)
	asset0015(t, a.approvalEnv, d)
	// 两个候选必须一起迁到新稿并进入新代，原始结论保留。
	if d.RevisionID == a.before.ID || d.MatchEpoch != 2 || db.HcmPerReview.Query().CountX(ctx) != 4 {
		t.Error("退审接手后同名候选未在新稿整组换代")
	}
	reviewer := db.HcmDirectGrant.Query().Where(hcmdirectgrant.ItemID("per.checkName")).OnlyX(ctx)
	a.checkNames(t, reviewer.MembershipID)
	for _, row := range db.HcmPerReview.Query().AllX(ctx) {
		if row.Generation == 2 && (row.RevisionID != d.RevisionID || row.State != "PENDING" || row.Verdict != nil) {
			t.Fatal("新代未绑定当前稿或继承旧结论")
		}
	}
	a.checker.call(t, approvalPath+"preview", approvalAction(got, "SUBMIT"), 409)
}

// TestPER0016Confirmed 已完成到岗确认即便执行仍未落账也只能另派补查。
func TestPER0016Confirmed(t *testing.T) {
	a := approvalAt(t, takeoverItems, "4001")
	officer := a.approvalAgent(t, "takeover", "entry")
	reasonVault0016(t, officer)
	onboardFixture(t, a)
	out := executionReady(t, a)
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	r := db.HcmRevision.Query().OnlyX(ctx)
	d := seedDocket0016(t, a, r)
	db.HcmPerDocket.UpdateOne(d).SetStage("ARRIVAL").ExecX(ctx)
	sample := &takeoverSample{approvalEnv: a, officer: officer, docket: d, before: r}
	sample.revokeEntry0016(t)
	// 已有独立亲验和到岗确认，不允许旧经办失权后重新接手。
	sample.confirmArrival(t)
	q := approvalAction(out, "TAKEOVER")
	q["reason"], q["takeoverMemberId"] = "原人已失权", db.HcmDirectGrant.Query().Where(hcmdirectgrant.ItemID("per.takeover")).OnlyX(ctx).MembershipID
	officer.call(t, approvalPath+"preview", q, 409)
}

// confirmArrival 固定单据和已获批准的执行，分别登记报到、亲验和本次确认。
func (a *takeoverSample) confirmArrival(t *testing.T) {
	t.Helper()
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	r := a.before
	c := db.HcmCommand.Query().Where(hcmcommand.ActionCode("PER_APPROVE")).OnlyX(ctx)
	e := db.HcmExecution.Query().OnlyX(ctx)
	fact := func(kind string, n int64) *ent.HcmPerArrivalCreate {
		return db.HcmPerArrival.Create().SetTenantID(1).SetBookID(1).SetRevisionID(r.ID).SetCaseID(r.CaseID).
			SetMemberID(r.OwnerMemberID).SetBindingID(r.OwnerBindingID).SetActorKey("m1").SetCommandID(c.ID).
			SetKind(kind).SetEpisodeKey("arrival").SetFactNo(n).SetActualDay(*r.BusinessDate).SetProofRef("reported").SetBasisDigest(e.InputDigest)
	}
	report := fact("REPORT", 1).SaveX(ctx)
	check := fact("INSPECT", 2).SetPriorID(report.ID).SetInspectedAt(c.CreatedAt).SaveX(ctx)
	db.HcmPerArrivalCheck.Create().SetTenantID(1).SetBookID(1).SetRevisionID(r.ID).SetCaseID(r.CaseID).SetTryKey("confirmed").
		SetArrivalID(report.ID).SetInspectionID(check.ID).SetEntryExecID(e.ID).SetEdition(1).SetState("CONFIRMED").SetBlocks([]byte("[]")).SetCommandID(c.ID).ExecX(ctx)
}

// TestPER0016Proxy 未取得代录动作及字段权不能接代录稿，核权后只移交本代。
func TestPER0016Proxy(t *testing.T) {
	a := takeoverFixture(t)
	a.revokeEntry0016(t)
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	db.HcmPerDocket.UpdateOne(a.docket).SetFillMode("PROXY").SetWriterRef("old").ExecX(ctx)
	a.officer.call(t, approvalPath+"preview", a.in, 403)
	perDirect(t, a.fixture, a.account, "proxyFill")
	approvalConfirm(t, a.officer, a.in)
	d := db.HcmPerDocket.Query().OnlyX(ctx)
	if *d.WriterRef != fmt.Sprint(d.OwnerBindingID) || d.FillEpoch != 2 || d.FillMode != "PROXY" {
		t.Fatal("代录填写资格没有随接手换代")
	}
}

// TestPER0016CrossScope 查重冲突时原经办仍有本店范围，只能交给覆盖两店的经办。
func TestPER0016CrossScope(t *testing.T) {
	a := takeoverFixture(t)
	a.call(t, approvalPath+"publish", approvalRule(t, a.matchEnv, object{"mode": "PERSON", "personKey": "m2"}), 200)
	a.nameRow(t, "P0010")
	a.conflictStore(t)
	a.officer.call(t, approvalPath+"preview", a.in, 403)
	q := directRequest(t, a.fixture, a.account, "GRANT")
	q["objectId"], q["itemId"] = "b", "per.entry"
	directCommit(t, a.fixture, q)
	got := approvalConfirm(t, a.officer, a.in)
	if got["data"] != nil {
		t.Fatal("接手回执暴露冲突人资料")
	}
}

// conflictStore 同一企业另一家门店的候选在办登记。
func (a *takeoverSample) conflictStore(t *testing.T) {
	t.Helper()
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	p := db.HcmPerPerson.Query().OnlyX(ctx)
	r := db.HcmRevision.GetX(ctx, p.RevisionID)
	(&transferEnv{termEnv: &termEnv{approvalEnv: a.approvalEnv}}).receivingOrg(t)
	db.HcmPerDocket.Create().SetTenantID(1).SetBookID(1).SetCaseID(r.CaseID).SetRootCaseID(r.CaseID).SetRevisionID(r.ID).
		SetKind("ENTRY").SetSubjectKey(p.PersonKey).SetPersonID(p.ID).SetCompanyKey("co1").SetOrgID(4002).SetOwnerMember(a.docket.OwnerMember).
		SetOwnerBindingID(a.docket.OwnerBindingID).SetStage("ARRIVAL").SetFillMode("SELF").SetWriterRef("other").SetFillEpoch(1).
		SetAllowedFields([]byte("[]")).SetBasisDigest("other").SetForm([]byte("{}")).ExecX(ctx)
}

// TestPER0016WaitNames 未办完的新一代核对不能沿用旧结论送审。
func TestPER0016WaitNames(t *testing.T) {
	a := takeoverFixture(t)
	a.revokeEntry0016(t)
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	officer := db.HcmDirectGrant.Query().Where(hcmdirectgrant.ItemID("per.takeover")).OnlyX(ctx)
	perDirect(t, a.fixture, float64(officer.UserID), "approve")
	a.call(t, approvalPath+"publish", approvalRule(t, a.matchEnv, object{"mode": "PERSON", "personKey": "m3"}), 200)
	a.nameRow(t, "P0011")
	got := approvalConfirm(t, a.officer, a.in)
	a.checker.call(t, approvalPath+"preview", approvalAction(got, "SUBMIT"), 409)
	if db.HcmTask.Query().ExistX(ctx) {
		t.Fatal("待核对单据提前进入审批")
	}
}

// TestPER0016Supplement 接手补交单后只能延续补件，禁止借旧完整草稿直接送审。
func TestPER0016Supplement(t *testing.T) {
	a := takeoverFixture(t)
	a.revokeEntry0016(t)
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	officer := db.HcmDirectGrant.Query().Where(hcmdirectgrant.ItemID("per.takeover")).OnlyX(ctx)
	perDirect(t, a.fixture, float64(officer.UserID), "approve")
	a.call(t, approvalPath+"publish", approvalRule(t, a.matchEnv, object{"mode": "PERSON", "personKey": "m3"}), 200)
	db.HcmPerDocket.UpdateOne(a.docket).SetStage("SUPPLEMENT").ExecX(ctx)
	got := approvalConfirm(t, a.officer, a.in)
	a.checker.call(t, approvalPath+"preview", approvalAction(got, "SUBMIT"), 409)
}
