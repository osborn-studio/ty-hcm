// 核准永久号和证件唯一对应同一档案，免核同名仍要核实整组可办理范围。
package server_test

import (
	"maps"
	"testing"
	"time"

	"go-wind-admin/app/admin/service/internal/data/ent/hcmdirectgrant"
	"go-wind-admin/pkg/entgo/viewer"
)

// uniqueEntry16 第二雇主核准永久号与证件号均指向已有人员。
func uniqueEntry16(t *testing.T) *takeoverSample {
	t.Helper()
	a := approvalAt(t, takeoverItems, "4001")
	officer := a.approvalAgent(t, "takeover")
	reasonVault0016(t, officer)
	perDirect(t, a.fixture, a.account, "entry")
	spec := onboardFixture(t, a)
	secondOrigin(t, a, "co2")
	spec["company"], spec["sourceKey"] = "co2", "row-b"
	saved := freeEntry(t, a, spec, "unit2")
	// 本单和第二雇主的规则与登记一致。
	rule := approvalRule(t, a.matchEnv, object{"mode": "PERSON", "personKey": "m2"})
	rule["source"].(object)["sourceKey"] = "row-b"
	a.call(t, approvalPath+"publish", rule, 200)
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	r := db.HcmRevision.Query().OnlyX(ctx)
	next := db.HcmDirectGrant.Query().Where(hcmdirectgrant.ItemID("per.approve")).OnlyX(ctx)
	q := approvalAction(saved, "TAKEOVER")
	q["takeoverMemberId"], q["reason"] = next.MembershipID, "原经办失去门店范围"
	return &takeoverSample{a, officer, seedCompanyDocket16(t, a, r, "co2"), r, q}
}

// TestPER0016UniqueNames 可信唯一命中时异名旧档仍在二店任职，不得借免核同名跳过二店。
func TestPER0016UniqueNames(t *testing.T) {
	a := uniqueEntry16(t)
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	root := a.nameCandidate(t, "P0007")
	db.HcmPerIdentifier.Create().SetTenantID(1).SetOriginBookID(1).SetRevisionID(root.RevisionID).SetPersonID(root.ID).
		SetKind("VERIFIED").SetNamespace("test").SetSourceKey("verify").SetValueKey(sourceRow()["verified"].(string)).
		SetProofRef("approval").SetValidFrom(time.Now().AddDate(-1, 0, 0)).ExecX(ctx)
	prior := a.nameCandidate(t, "P0010")
	a.otherPrimary16(t, prior)
	db.HcmPerPerson.UpdateOne(prior).SetDisplayName("归并前姓名").SetState("MERGED").SetCanonicalID(root.ID).AddVersion(1).ExecX(ctx)
	a.revokeEntry0016(t)
	if code := personnelHTTPCode(t, a.officer, approvalPath+"preview", a.in); code != 403 {
		t.Errorf("唯一命中漏验二店，得到 %d", code)
	}
	// 补权后再改归并旧档版次，旧预览必须失效。
	a.checkUnique16(t, prior.ID)
}

// checkUnique16 唯一匹配只绑定权限和依据，不得生成同名任务或升代。
func (a *takeoverSample) checkUnique16(t *testing.T, id int64) {
	t.Helper()
	grant := directRequest(t, a.fixture, a.account, "GRANT")
	grant["objectId"], grant["itemId"] = "b", "per.entry"
	directCommit(t, a.fixture, grant)
	old := pendingAction(t, a.officer, maps.Clone(a.in))
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	db.HcmPerPerson.UpdateOneID(id).AddVersion(1).ExecX(ctx)
	a.officer.call(t, approvalPath+"change", old, 409)
	approvalConfirm(t, a.officer, a.in)
	d := db.HcmPerDocket.GetX(ctx, a.docket.ID)
	if d.OwnerEpoch != 2 || d.MatchEpoch != 1 || db.HcmPerReview.Query().ExistX(ctx) || db.HcmPerTaskPool.Query().ExistX(ctx) {
		t.Fatal("唯一匹配未接手或多派了同名任务")
	}
}
