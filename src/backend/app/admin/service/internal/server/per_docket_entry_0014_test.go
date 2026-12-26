// 入职退审只退本次采用及额外预留，活跃在办直到入职或整单取消才解除。
package server_test

import (
	"bytes"
	"errors"
	"testing"

	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmrevision"
	"go-wind-admin/app/admin/service/internal/flow"
	"go-wind-admin/pkg/entgo/viewer"
)

// pendingEntry14 按登记发起真实首稿，合成材料模拟第 3 批已完成的核实。
func pendingEntry14(t *testing.T) (*approvalEnv, *ent.HcmPerDocket, object) {
	t.Helper()
	a := approvalAt(t, originalCatalog0015, "4001")
	onboardFixture(t, a)
	draft := a.completeEntry(t, true)
	a.call(t, approvalPath+"publish", approvalRule(t, a.matchEnv, object{"mode": "PERSON", "personKey": "m2"}), 200)
	installPool0015(t, a.fixture)
	ctx, db := viewer.NewSystemViewerContext(t.Context()), a.db.Client
	row := db.HcmRevision.Query().OnlyX(ctx)
	ensure(t, issueInput(t, a, row).issue14(ctx, nil))
	// 本例走登记、材料和本人填写完成后的送审，审核资格由真实账户取得。
	d := db.HcmPerDocket.Query().OnlyX(ctx)
	d = db.HcmPerDocket.UpdateOne(d).SetStage("VERIFY").AddVersion(1).SaveX(ctx)
	asset0015(t, a, d)
	out := approvalConfirm(t, a.reader, approvalAction(draft, "SUBMIT"))
	return a, d, out
}

// TestPER0014EntryReopen 退审后开户发起的在办不能凭空释放或由另一单取代。
func TestPER0014EntryReopen(t *testing.T) {
	a, d, out := pendingEntry14(t)
	ctx, db := viewer.NewSystemViewerContext(t.Context()), a.db.Client
	before := db.HcmRevision.GetX(ctx, d.RevisionID)
	q := approvalAction(out, "WITHDRAW")
	closed := approvalConfirm(t, a.reader, q)
	after := db.HcmRevision.GetX(ctx, d.RevisionID)
	current := db.HcmPerDocket.GetX(ctx, d.ID)
	e := db.HcmPerExclusion.Query().OnlyX(ctx)
	if current.RevisionID == before.ID || current.RevisionID != e.RevisionID || e.ClosedAt != nil || e.Version != 2 || e.CaseID != before.CaseID ||
		!bytes.Equal(before.Snapshot, after.Snapshot) || after.ApprovalState != "WITHDRAWN" || closed["revisionNo"] != "2" {
		t.Fatal("入职在办没有保留至新修订")
	}
	// 采用和预留只退本次，换原单与登记号也不能重新发起。
	checkEntry14(t, a, d)
}

// checkEntry14 旧意见、材料与段号仍可还原。另一登记不能抢占相同的业务根。
func checkEntry14(t *testing.T, a *approvalEnv, d *ent.HcmPerDocket) {
	t.Helper()
	ctx, db := viewer.NewSystemViewerContext(t.Context()), a.db.Client
	if db.HcmPerClaim.Query().OnlyX(ctx).State != "RELEASED" || db.HcmPerSeat.Query().OnlyX(ctx).State != "RELEASED" ||
		db.HcmFileRef.Query().CountX(ctx) != 2 {
		t.Fatal("旧材料被改写或未释放额外预约")
	}
	a.reader.call(t, draftPath+"create", draftCreate(), 200)
	second := db.HcmRevision.Query().Where(hcmrevision.CaseIDNEQ(d.CaseID)).OnlyX(ctx)
	if err := issueInput(t, a, second).issue14(ctx, nil); !errors.Is(err, flow.ErrConflict) {
		t.Fatal("入职在办被绕过", err)
	}
}
