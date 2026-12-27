// 第二雇主入职沿用核准唯一档案，接手后仍要查询经办人的整组现时权限。
package server_test

import (
	"testing"

	"go-wind-admin/app/admin/service/internal/data/ent/hcmdirectgrant"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmrevision"
	"go-wind-admin/pkg/entgo/viewer"
)

// employerNames16 第一家雇主已实际落账，异名旧档仍在二店任职。
func employerNames16(t *testing.T) (*takeoverSample, object) {
	t.Helper()
	a := approvalAt(t, func(items []object) []object { return grantOriginal0015(takeoverItems(items)) }, "4001")
	spec := onboardFixture(t, a)
	out := executionReady(t, a)
	authorizeOnboard(t, a, spec)
	approvalConfirm(t, a.reader, entryAction(out, "DISPATCH"))
	verifyOnboard(t, a)
	// 独立第三人承担第二雇主的审批，接手者与原经办均不能审批。
	sample := &takeoverSample{approvalEnv: a, officer: a.approvalAgent(t, "takeover", "approve")}
	reasonVault0016(t, sample.officer)
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	root := db.HcmPerPerson.Query().OnlyX(ctx)
	prior := sample.nameCandidate(t, "P0010")
	sample.otherPrimary16(t, prior)
	db.HcmPerPerson.UpdateOne(prior).SetDisplayName("曾用姓名").SetState("MERGED").SetCanonicalID(root.ID).AddVersion(1).ExecX(ctx)
	sample.secondDraft16(t, spec)
	return sample, sample.secondGrant16(t)
}

// secondDraft16 复用第二雇主的核准来源并实际上传原件。
func (a *takeoverSample) secondDraft16(t *testing.T, spec object) {
	t.Helper()
	secondOrigin(t, a.approvalEnv, "co2")
	spec["company"], spec["sourceKey"], spec["payor"], spec["legal"] = "co2", "row-b", "co2", "co2"
	saved := freeEntry(t, a.approvalEnv, spec, "unit2")
	rule := approvalRule(t, a.matchEnv, object{"mode": "PERSON", "personKey": "m3"})
	rule["source"].(object)["sourceKey"] = "row-b"
	a.call(t, approvalPath+"publish", rule, 200)
	// 只登记新入职，原人和第一份雇佣均保留。
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	a.before = db.HcmRevision.Query().Where(hcmrevision.ApprovalState("DRAFT")).OnlyX(ctx)
	a.docket = seedCompanyDocket16(t, a.approvalEnv, a.before, "co2")
	installPool0015(t, a.fixture)
	perDirect(t, a.fixture, a.account, "entry")
	next := db.HcmDirectGrant.Query().Where(hcmdirectgrant.ItemID("per.entry"), hcmdirectgrant.UserID(int64(a.account.(float64)))).OnlyX(ctx)
	a.in = approvalAction(saved, "TAKEOVER")
	a.in["takeoverMemberId"], a.in["reason"] = next.MembershipID, "转交覆盖二店的经办人"
	a.revokeEntry0016(t)
}

// secondGrant16 独立授予接手人二店经办权限。
func (a *takeoverSample) secondGrant16(t *testing.T) object {
	t.Helper()
	q := directRequest(t, a.fixture, a.account, "GRANT")
	q["objectId"], q["itemId"] = "b", "per.entry"
	return directCommit(t, a.fixture, q)
}

// deniedSecond16 撤销二店授权后应拒绝，另一门店的权限仍然有效。
func (a *takeoverSample) deniedSecond16(t *testing.T, grant object, f *fixture, q object) {
	t.Helper()
	rev := directRequest(t, a.fixture, a.account, "REVOKE")
	rev["recordId"], rev["recordVersion"] = grant["id"], grant["version"]
	directCommit(t, a.fixture, rev)
	if code := personnelHTTPCode(t, f, approvalPath+"preview", q); code != 403 {
		t.Errorf("接手人失去二店权限后 %v 返回 %d", q["action"], code)
	}
}

// TestPER0016SubmitNames 接手时有两店权，之后分别在送审和独立审批时只撤二店。
func TestPER0016SubmitNames(t *testing.T) {
	a, grant := employerNames16(t)
	got := approvalConfirm(t, a.officer, a.in)
	asset0015(t, a.approvalEnv, a.docket)
	q := approvalAction(got, "SUBMIT")
	a.deniedSecond16(t, grant, a.checker, q)
	grant = a.secondGrant16(t)
	sent := approvalConfirm(t, a.checker, q)
	completeView0015(t, a.approvalEnv, "approval_agent")
	approve := approvalAction(sent, "APPROVE")
	a.deniedSecond16(t, grant, a.officer, approve)
	a.secondGrant16(t)
	approvalConfirm(t, a.officer, approve)
}
