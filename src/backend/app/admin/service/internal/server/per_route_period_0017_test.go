// 同店换岗只核原店，期间覆盖与受阻登记仍要独立查验。
package server_test

import (
	"crypto/rand"
	"testing"
	"time"

	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmdirectgrant"
	"go-wind-admin/pkg/entgo/viewer"
)

// TestPER0017SameStoreBlock 批准后增加双人核准的原公司期间锁。没有第二家门店也要完整登记受阻。
func TestPER0017SameStoreBlock(t *testing.T) {
	a, _ := readyRoute15(t)
	a.transferGrant(t, a.account, "transfer_execute", "a")
	draft, d := (storeRoute15{"TRANSFER", true}).register(t, a)
	out := approvalConfirm(t, a.reader, approvalAction(draft, "SUBMIT"))
	out = approvalConfirm(t, a.checker, approvalAction(out, "APPROVE"))
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	row := db.HcmRevision.GetX(ctx, d.RevisionID)
	// 此前无锁，不能凭空申报受阻。
	a.checker.call(t, approvalPath+"preview", entryAction(out, "BLOCK"), 409)
	a.moveLock15(t, row, "co1")
	q := entryAction(out, "BLOCK")
	b := approvalConfirm(t, a.checker, q)
	a.checker.call(t, approvalPath+"change", q, 200)
	(&closing0017{termEnv: a.termEnv, row: row}).blocked(t, b)
	if db.HcmPerDocket.GetX(ctx, d.ID).OtherOrgID != nil {
		t.Fatal("受阻写入了虚构接收店")
	}
}

// moveLock15 授权来源、原公司和异动日期均用实际批准的原件。
func (a *transferEnv) moveLock15(t *testing.T, row *ent.HcmRevision, company string) {
	t.Helper()
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	other := db.HcmDirectGrant.Query().Where(hcmdirectgrant.ItemID("per.transfer_execute")).OnlyX(ctx)
	when := time.Now().UTC().Add(-time.Second)
	raw, digest := digestSpec(t, object{"bookId": "1", "company": company, "business": "TRANSFER", "from": a.day.Format(time.DateOnly)})
	p := db.HcmPerPolicy.Create().SetTenantID(1).SetKind("APPROVAL").SetPolicyKey("period-" + rand.Text()).
		SetRevisionNo(1).SetApprovalRef("approved-period").SetValidFrom(a.day).SetSpec(raw).SetDigest(digest).
		SetState("REQUESTED").SetMakerBindingID(row.OwnerBindingID).SaveX(ctx)
	// 两个自然人的真实绑定分别签发。
	db.HcmPerPolicy.UpdateOne(p).SetState("CONFIRMED").SetCheckerBindingID(other.BindingID).SetDecisionAt(when).AddVersion(1).ExecX(ctx)
	db.HcmPerPeriodLock.Create().SetTenantID(1).SetBookID(1).SetCompanyKey(company).SetBusinessCode("TRANSFER").
		SetPolicyID(p.ID).SetActivatedAt(when).SetProofKey("approved-period").SetValidFrom(a.day).SetValidUntil(a.day.AddDate(0, 0, 1)).ExecX(ctx)
}
