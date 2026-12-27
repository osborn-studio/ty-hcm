// 关联改期在预览和确认之间出现时，原单的未到处理也必须整笔回滚。
package server_test

import (
	"testing"

	"go-wind-admin/app/admin/service/internal/cleanup"
	"go-wind-admin/app/admin/service/internal/data/ent"
	s "go-wind-admin/app/admin/service/internal/data/ent/hcmperseat"
	"go-wind-admin/pkg/entgo/viewer"
)

// TestPER0032LinkedNoShow 已核未到的原单须等改期有明确结束证据才可退还。
func TestPER0032LinkedNoShow(t *testing.T) {
	a, draft, spec := entry0037(t, true)
	officer := a.approvalAgent(t, "execute", "terminate")
	spec["arrivalState"] = "CANCELLED"
	ap := a.approve0031(t, draft, spec)
	reasonVault0016(t, officer)
	q := pendingAction(t, officer, cancel0017(ap, "NO_SHOW"))
	// 确认前出现改期，请求不能释放任何一项资源或留下未到记录。
	child := a.pendingDate0032(t)
	officer.call(t, approvalPath+"change", q, 409)
	a.heldAfterDate0032(t)
	// 子单作废后独立预览，原有两片和工号数量一次退清。
	ctx, db := viewer.NewSystemViewerContext(t.Context()), a.db.Client
	db.HcmRevision.UpdateOneID(child).SetApprovalState("VOID").AddVersion(1).ExecX(ctx)
	out := approvalConfirm(t, officer, cancel0017(ap, "NO_SHOW"))
	if out["execution"] != "TERMINATED" || db.HcmPerNumberHold.Query().OnlyX(ctx).State != "RETURNED" ||
		db.HcmPerSeat.Query().Where(s.State("RELEASED")).CountX(ctx) != 2 || db.HcmPerArrival.Query().OnlyX(ctx).Kind != "NO_SHOW" {
		t.Fatal("解除改期后未按原单退清")
	}
}

// pendingDate0032 独立子单和当前修订同时出现，不得根据没有新增编制判为已结束。
func (a *approvalEnv) pendingDate0032(t *testing.T) int64 {
	t.Helper()
	ctx := viewer.NewSystemViewerContext(t.Context())
	tx, err := a.db.Client.Tx(ctx)
	ensure(t, err)
	defer cleanup.Finish(tx.Rollback)
	d := tx.HcmPerDocket.Query().OnlyX(ctx)
	c := tx.HcmCase.Create().SetTenantID(d.TenantID).SetBookID(d.BookID).SetCompanyKey(d.CompanyKey).
		SetBusinessCode("PER").SetObjectKey("entry-date-32").SaveX(ctx)
	// 原单与子单各有单号，子单指向本次原批准。
	v := tx.HcmRevision.Create().SetTenantID(d.TenantID).SetBookID(d.BookID).SetCaseID(c.ID).SetRevisionNo(c.CurrentNo).
		SetFormKey("entry_date").SetFormVersion("v1").SetApprovalState("DRAFT").SetOwnerMemberID(d.OwnerMember).
		SetOwnerBindingID(d.OwnerBindingID).SetPayload([]byte("{}")).SetSnapshot([]byte("{}")).SaveX(ctx)
	linkDate0032(t, tx, d, v)
	ensure(t, tx.Commit())
	return v.ID
}

// linkDate0032 按实际核准的公司、本人、门店及经办留存关联。
func linkDate0032(t *testing.T, tx *ent.Tx, d *ent.HcmPerDocket, v *ent.HcmRevision) {
	t.Helper()
	tx.HcmPerDocket.Create().SetTenantID(d.TenantID).SetBookID(d.BookID).SetCaseID(v.CaseID).SetRevisionID(v.ID).
		SetRootCaseID(d.CaseID).SetParentRevisionID(d.RevisionID).SetKind("ENTRY_DATE").SetSubjectKey(d.SubjectKey).
		SetCompanyKey(d.CompanyKey).SetOrgID(d.OrgID).SetOwnerMember(d.OwnerMember).SetOwnerBindingID(d.OwnerBindingID).
		SetStage("REVIEW").SetFillMode("NONE").SetFillEpoch(1).SetAllowedFields([]byte("[]")).SetBasisDigest(d.BasisDigest).
		SetForm([]byte("{}")).ExecX(viewer.NewSystemViewerContext(t.Context()))
}

// heldAfterDate0032 业务冲突不能留下任何一项完成或释放记录。
func (a *approvalEnv) heldAfterDate0032(t *testing.T) {
	t.Helper()
	ctx, db := viewer.NewSystemViewerContext(t.Context()), a.db.Client
	if db.HcmPerClaim.Query().OnlyX(ctx).State != "OPEN" || db.HcmPerNumberHold.Query().OnlyX(ctx).State != "RESERVED" ||
		db.HcmPerSeat.Query().Where(s.State("HELD")).CountX(ctx) != 2 || db.HcmPerExclusion.Query().OnlyX(ctx).ClosedAt != nil {
		t.Fatal("改期在办时提前释放原单")
	}
	if db.HcmPerInstruction.Query().OnlyX(ctx).SealedAt != nil || db.HcmPerArrival.Query().ExistX(ctx) ||
		db.HcmExecution.Query().OnlyX(ctx).State != "READY" {
		t.Fatal("改期在办时封止或记录未到事实")
	}
}
