// 接收方主账和办理账套必须相同，跨账草稿不能产生待执行的批准。
package server_test

import (
	"testing"

	"go-wind-admin/app/admin/service/internal/data/ent/hcmbookorg"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperclaim"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperseat"
	"go-wind-admin/pkg/entgo/viewer"
)

// TestPER0017ReceivingBook 公司不同仍能同账办理，接收主账不同时拒绝送审。
func TestPER0017ReceivingBook(t *testing.T) {
	// 跨公司调动和支援分别走各自的受理及预览。
	t.Run("Transfer", func(t *testing.T) {
		a := transferSetup(t, true)
		a.allowPeriod(t, "", "")
		draft := a.reader.call(t, transferPath+"create", a.source(t, "co2", a.day), 200)
		a.rejectOtherBook0017(t, draft)
	})
	t.Run("Secondment", func(t *testing.T) {
		a := loanSetup(t)
		draft := a.reader.call(t, loanPath+"create", a.loanSource(t, a.loanSpec(t)), 200)
		a.rejectOtherBook0017(t, draft)
	})
}

// rejectOtherBook0017 在预览后只改接收店主账，重查和持旧签名确认均应失败。
func (a *transferEnv) rejectOtherBook0017(t *testing.T, draft object) {
	t.Helper()
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	req := pendingAction(t, a.reader, approvalAction(draft, "SUBMIT"))
	link := db.HcmBookOrg.Query().Where(hcmbookorg.TenantID(1), hcmbookorg.OrgID(4002), hcmbookorg.Business("HR"), hcmbookorg.Purpose("PRIMARY")).OnlyX(ctx)
	other := db.HcmBook.Create().SetTenantID(1).SetCode("receiving").SetName("接收核算").SetStatus("ENABLED").SetTimeZone(a.book.TimeZone).SaveX(ctx)
	// 只换账套，不撤销两侧门店权限。
	db.HcmBookOrg.UpdateOne(link).SetBookID(other.ID).ExecX(ctx)
	a.reader.call(t, approvalPath+"preview", approvalAction(draft, "SUBMIT"), 409)
	a.reader.call(t, approvalPath+"change", req, 409)
	if db.HcmPerClaim.Query().Where(hcmperclaim.State("OPEN")).ExistX(ctx) || db.HcmPerSeat.Query().Where(hcmperseat.State("HELD")).ExistX(ctx) {
		t.Fatal("跨账送审产生了受理来源或预占")
	}
	// 恢复原主账后，同一草稿重新预览并送审成功。
	db.HcmBookOrg.UpdateOne(link).SetBookID(link.BookID).ExecX(ctx)
	if got := approvalConfirm(t, a.reader, approvalAction(draft, "SUBMIT")); got["state"] != "PENDING" {
		t.Fatal("恢复账套后未进入审批")
	}
}
