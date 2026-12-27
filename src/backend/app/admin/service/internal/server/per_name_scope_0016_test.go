// 接手查重先按企业内真实候选和同根档案查全门店，再验证接手人。
package server_test

import (
	"maps"
	"testing"
	"time"

	"go-wind-admin/app/admin/service/internal/cleanup"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperreview"
	"go-wind-admin/pkg/entgo/viewer"
)

// otherPrimary16 合成人员在二店仍有有效雇佣及主职，未建在办登记。
func (a *takeoverSample) otherPrimary16(t *testing.T, p *ent.HcmPerPerson) {
	t.Helper()
	(&transferEnv{termEnv: &termEnv{approvalEnv: a.approvalEnv}}).receivingOrg(t)
	ctx := viewer.NewSystemViewerContext(t.Context())
	tx, err := a.db.Client.Tx(ctx)
	ensure(t, err)
	defer cleanup.Finish(tx.Rollback)
	job := tx.HcmPerEmployment.Create().SetTenantID(1).SetOriginBookID(1).SetRevisionID(p.RevisionID).SetPersonID(p.ID).SetEmploymentNo("prior").
		SetEmployerKey("co1").SetRelationKind("full").SetRelationProof("employment").SetLastEventID(tx.HcmEvent.Query().FirstIDX(ctx)).
		SetValidFrom(time.Now().UTC().AddDate(0, -1, 0)).SaveX(ctx)
	// 在一个事务内写入完整的在职期间。
	tx.HcmPerSegment.Create().SetTenantID(1).SetOriginBookID(1).SetRevisionID(p.RevisionID).SetEmploymentID(job.ID).
		SetValidFrom(job.ValidFrom).SetKind("PRIMARY").SetSegmentNo("prior").SetOrgID(4002).
		SetWorksiteKey("S2").SetSiteZone(a.book.TimeZone).SetPositionKey("post2").SetShareKey("prior").SetFte("1").
		SetQuotaKey("prior").SetOccupancyKey("prior").SetPayGroup("pay1").SetPayorKey("co1").SetCurrency("CNY").SetProofRef("approved").ExecX(ctx)
	ensure(t, tx.Commit())
}

// TestPER0016FirstNames 首稿预览后新增异店同名人，旧名单不能继续签署。
func TestPER0016FirstNames(t *testing.T) {
	a := takeoverFixture(t)
	a.revokeEntry0016(t)
	a.call(t, approvalPath+"publish", approvalRule(t, a.matchEnv, object{"mode": "PERSON", "personKey": "m2"}), 200)
	a.nameRow(t, "P0008")
	old := pendingAction(t, a.officer, maps.Clone(a.in))
	a.otherPrimary16(t, a.nameCandidate(t, "P0010"))
	a.officer.call(t, approvalPath+"preview", a.in, 403)
	a.officer.call(t, approvalPath+"change", old, 403)
	// 补齐二店权限后须按两人重派，不能仅恢复旧人。
	q := directRequest(t, a.fixture, a.account, "GRANT")
	q["objectId"], q["itemId"] = "b", "per.entry"
	directCommit(t, a.fixture, q)
	approvalConfirm(t, a.officer, a.in)
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	if db.HcmPerReview.Query().Where(hcmperreview.Generation(2), hcmperreview.ObjectKeyIn("P0008", "P0010")).CountX(ctx) != 2 {
		t.Fatal("首稿接手漏派新增候选")
	}
}
