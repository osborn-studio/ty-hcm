// 同一公司调店只动主职，劳务免占的支援继续使用原岗位的核准份额。
package server_test

import (
	"testing"
	"time"

	u "go-wind-admin/app/admin/service/internal/data/ent/hcmperseat"
	j "go-wind-admin/app/admin/service/internal/data/ent/hcmpersegment"
	"go-wind-admin/pkg/entgo/viewer"
)

// TestPER0044KeepStorePart 跨店仍属同一雇佣，独立兼岗不能因此截止或重复扣额。
func TestPER0044KeepStorePart(t *testing.T) {
	a, officer := arrival48(t)
	a.otherPosition44(t)
	part := a.extra48(t, "other-store", nil)
	sent := a.sentMove44(t, a.transferInput48(t, a.source(t, "co1", a.day)))
	received := a.receive15(t, sent)
	ready := approvalConfirm(t, a.checker, approvalAction(received, "APPROVE"))
	a.confirmMove44(t, officer, ready)
	a.checkPart48(t, part, false)
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	next := db.HcmPerSegment.Query().Where(j.Kind("PRIMARY"), j.ValidUntilIsNil()).OnlyX(ctx)
	if next.OrgID != 4002 || next.EmploymentID != part.EmploymentID || db.HcmPerSeat.Query().Where(u.State("USED")).CountX(ctx) != 2 {
		t.Fatal("同司调店错误更换雇佣或改变兼岗")
	}
}

// laborParent44 原岗的免占原因在本企业的密封用途下核实。
func laborParent44(t *testing.T) (*arrivalTeam48, object) {
	t.Helper()
	x := loanSetup(t)
	keys := moveVault47(t, x.reader, x.checker)
	a := &arrivalTeam48{x, keys.Reader(1, "EXEMPT_REASON", 2)}
	a.freeSource48(t)
	spec := a.loanSpec(t)
	spec["target"].(object)["relation"] = "LABOR"
	return a, spec
}

// TestPER0044ExemptSupport 免占父岗沿用份额、期间和工资组合，不另补实占或释放。
func TestPER0044ExemptSupport(t *testing.T) {
	a, spec := laborParent44(t)
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	before := db.HcmPerSeat.Query().OnlyX(ctx)
	a.loanApply(t, spec)
	a.visibleExemptLoan44(t)
	parent := db.HcmPerSegment.Query().Where(j.Kind("PRIMARY"), j.ValidUntilIsNil()).OnlyX(ctx)
	child := db.HcmPerSegment.Query().Where(j.Kind("SECONDMENT")).OnlyX(ctx)
	if !parent.SeatExempt || child.ParentID == nil || *child.ParentID != parent.ID || child.ShareKey != parent.ShareKey || child.Fte != parent.Fte || child.PayGroup != parent.PayGroup ||
		child.PayorKey != parent.PayorKey || child.Currency != parent.Currency || !child.ValidFrom.Equal(a.day) || child.ValidUntil == nil || !child.ValidUntil.Equal(a.day.AddDate(0, 0, 3)) {
		t.Fatal("免占父岗的支援依据或期间错位")
	}
	// 历史实占不动，不给支援补假席位。
	after := db.HcmPerSeat.Query().OnlyX(ctx)
	if after.ID != before.ID || after.Version != before.Version || after.State != "RELEASED" {
		t.Fatal("支援额外扣退编制")
	}
}

// visibleExemptLoan44 接收店只能看到支援段，回查不要求父岗补出一行实际占用。
func (a *transferEnv) visibleExemptLoan44(t *testing.T) {
	t.Helper()
	a.transferGrant(t, a.account, "roster", "b")
	q := object{"day": a.day.Format(time.DateOnly), "grain": "SEGMENT"}
	if oneRoster(t, rosterQuery(t, a.checker, q))["kind"] != "SECONDMENT" {
		t.Fatal("接收店无法按原份额查到支援")
	}
}

// TestPER0044ExemptSupportGuard 免占不免派出核验，跨期、换组、其他份额和失效原因分别拒绝。
func TestPER0044ExemptSupportGuard(t *testing.T) {
	a, spec := laborParent44(t)
	share := spec["share"]
	spec["share"] = "another"
	a.reader.call(t, loanPath+"create", a.loanSource(t, spec), 409)
	spec["share"] = share
	target := spec["target"].(object)
	group := target["payGroup"]
	target["payGroup"] = "wrong"
	a.reader.call(t, loanPath+"create", a.loanSource(t, spec), 409)
	target["payGroup"] = group
	// 起点早于免占原岗，以及原免占原因不再可核，两者都不能办。
	spec["effectiveOn"] = a.day.AddDate(0, 0, -4).Format(time.DateOnly)
	a.reader.call(t, loanPath+"create", a.loanSource(t, spec), 409)
	spec["effectiveOn"] = a.day.Format(time.DateOnly)
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	parent := db.HcmPerSegment.Query().Where(j.SeatExempt(true)).OnlyX(ctx)
	db.HcmPerSecret.UpdateOneID(*parent.ExemptRef).SetPurgedAt(time.Now()).ClearCipher().ExecX(ctx)
	a.reader.call(t, loanPath+"create", a.loanSource(t, spec), 409)
}
