// 原主岗和接收岗分别按核准的劳务免占情况办理，不能以没有席位代替核准。
package server_test

import (
	"fmt"
	"testing"
	"time"

	"go-wind-admin/app/admin/service/internal/data/ent"
	b "go-wind-admin/app/admin/service/internal/data/ent/hcmperbasis"
	u "go-wind-admin/app/admin/service/internal/data/ent/hcmperseat"
	j "go-wind-admin/app/admin/service/internal/data/ent/hcmpersegment"
	"go-wind-admin/app/admin/service/internal/perstore"
	"go-wind-admin/pkg/entgo/viewer"
)

// freeSource48 在合成到岗后接续一段已核准的免占任职，不改写原实占历史。
func (a *arrivalTeam48) freeSource48(t *testing.T) {
	t.Helper()
	ctx, db := viewer.NewSystemViewerContext(t.Context()), a.db.Client
	main := db.HcmPerSegment.Query().OnlyX(ctx)
	start := a.day.AddDate(0, 0, -3)
	ref := a.reason48(t)
	tx, err := db.Tx(ctx)
	ensure(t, err)
	defer func() { _ = tx.Rollback() }()
	tx.HcmPerEmployment.UpdateOneID(main.EmploymentID).SetRelationKind("LABOR").AddVersion(1).ExecX(ctx)
	tx.HcmPerSeat.Update().Where(u.SegmentID(main.ID)).SetState("RELEASED").SetReleasedAt(time.Now()).SetReleaseRef("old").SetValidUntil(start).AddVersion(1).ExecX(ctx)
	tx.HcmPerSegment.UpdateOneID(main.ID).SetValidUntil(start).AddVersion(1).ExecX(ctx)
	tx.HcmPerBasis.Update().Where(b.SegmentID(main.ID)).SetValidUntil(start).ExecX(ctx)
	// 新段沿用原身份，引用独立受控原因。
	p := tx.HcmPerSegment.Create().SetTenantID(1).SetOriginBookID(1).SetRevisionID(main.RevisionID).SetEmploymentID(main.EmploymentID).
		SetSegmentNo("free-primary").SetKind("PRIMARY").SetOrgID(main.OrgID).SetWorksiteKey(main.WorksiteKey).SetSiteZone(main.SiteZone).
		SetValidFrom(start).SetPositionKey(main.PositionKey).SetQuotaKey(main.QuotaKey).SetOccupancyKey("exempt-1").SetSeatExempt(true).SetExemptRef(ref).
		SetShareKey(main.ShareKey).SetFte(main.Fte).SetPayGroup(main.PayGroup).SetPayorKey(main.PayorKey).SetCurrency(main.Currency).SetProofRef("free-approved").SaveX(ctx)
	ensure(t, tx.Commit())
	a.extraEvidence48(t, p)
}

// exemptTarget48 免占及原因仅写入核准原件，申请端只引用其版本。
func (a *arrivalTeam48) exemptTarget48(t *testing.T, relation string, ref int64) object {
	t.Helper()
	target := a.destination("co2")
	target["relation"], target["seatExempt"], target["exemptRef"] = relation, true, ref
	r := (storeRoute15{"TRANSFER", false}).source(t, a.transferEnv, target)
	a.policy(t, "APPROVAL", "occ2", object{"bookId": fmt.Sprint(a.book.ID), "company": "co2", "store": "4002", "sourceKey": r["sourceKey"], "sourceVersion": "1",
		"segmentNo": "segment-02", "arrivalDate": r["effectiveOn"], "quota": "quota2", "unit": "", "share": "share1", "amount": "1", "reserve": false})
	return a.paidInput48(t, r, "co2")
}

// TestPER0048ExemptToUsed 免转占核实目标预留，原免占任职不产生席位。
func TestPER0048ExemptToUsed(t *testing.T) {
	a, officer := arrival48(t)
	a.freeSource48(t)
	ready := a.approveArrival48(t, a.paidInput48(t, a.source(t, "co2", a.day), "co2"))
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	if db.HcmPerSeat.Query().Where(u.State("HELD")).CountX(ctx) != 1 {
		t.Fatal("接收方没有单独预留")
	}
	a.confirmMove44(t, officer, ready)
	a.checkSource48(t, true)
	post := db.HcmPerSegment.Query().Where(j.ValidUntilIsNil()).OnlyX(ctx)
	seat := db.HcmPerSeat.Query().Where(u.State("USED")).OnlyX(ctx)
	if post.SeatExempt || post.ExemptRef != nil || seat.SegmentID == nil || *seat.SegmentID != post.ID || !seat.ValidFrom.Equal(a.day) {
		t.Fatal("接收方未实占")
	}
}

// TestPER0048UsedToExempt 占转免在生效前不释放，办理后不占接收编制。
func TestPER0048UsedToExempt(t *testing.T) {
	a, officer := arrival48(t)
	a.exemptReceipt48(t, officer, false)
}

// TestPER0048ExemptBoth 双侧免占仍须实际核号与发号。
func TestPER0048ExemptBoth(t *testing.T) {
	a, officer := arrival48(t)
	a.freeSource48(t)
	a.exemptReceipt48(t, officer, true)
}

// exemptReceipt48 接收仍需在办、号段及审批，生效后以独立原因留证。
func (a *arrivalTeam48) exemptReceipt48(t *testing.T, officer *fixture, free bool) {
	t.Helper()
	ref := a.reason48(t)
	ready := a.approveArrival48(t, a.exemptTarget48(t, "LABOR", ref))
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	if db.HcmPerSeat.Query().Where(u.State("HELD")).ExistX(ctx) || db.HcmPerSeat.Query().Where(u.State("USED")).ExistX(ctx) == free {
		t.Fatal("批准时提前释放或虚构预占")
	}
	a.confirmMove44(t, officer, ready)
	a.checkSource48(t, free)
	a.checkExempt48(t, ref)
	if db.HcmPerNumberHold.Query().OnlyX(ctx).State != "USED" {
		t.Fatal("免占未发号")
	}
}

// checkSource48 有实占才在交接日释放，免占只截止任职。
func (a *arrivalTeam48) checkSource48(t *testing.T, free bool) {
	t.Helper()
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	p := db.HcmPerSegment.Query().Where(j.ValidUntil(a.day)).OnlyX(ctx)
	seats := db.HcmPerSeat.Query().Where(u.SegmentID(p.ID)).AllX(ctx)
	if p.SeatExempt != free || free && len(seats) != 0 {
		t.Fatal("免占原岗没有按核准事实结束")
	}
	if !free && (len(seats) != 1 || seats[0].State != "RELEASED" || !sameEnd48(seats[0].ValidUntil, &a.day)) {
		t.Fatal("调出方未按日释放")
	}
}

// checkExempt48 目标原因、任职和名额依据都必须落在同一原单。
func (a *arrivalTeam48) checkExempt48(t *testing.T, ref int64) {
	t.Helper()
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	p := db.HcmPerSegment.Query().Where(j.ValidUntilIsNil()).OnlyX(ctx)
	r := db.HcmPerBasis.Query().Where(b.SegmentID(p.ID), b.Kind("QUOTA")).OnlyX(ctx)
	if !p.SeatExempt || p.ExemptRef == nil || *p.ExemptRef != ref || p.OccupancyKey == "" || !p.ValidFrom.Equal(a.day) || r.RevisionID != p.RevisionID || r.ObjectKey != p.QuotaKey {
		t.Fatal("免占任职或依据缺失")
	}
	if !perstore.ExemptBasis(p, []*ent.HcmPerBasis{r}) {
		t.Fatal("免占依据无法核回原段")
	}
	if db.HcmPerSeat.Query().Where(u.RevisionID(p.RevisionID)).ExistX(ctx) {
		t.Fatal("免占接收方写入席位")
	}
}

// TestPER0048ExemptDenied 非劳务或原因不实不能借免占绕过目标编制。
func TestPER0048ExemptDenied(t *testing.T) {
	a, _ := arrival48(t)
	a.reader.call(t, movePath44, a.exemptTarget48(t, "FULL_TIME", a.reason48(t)), 409)
}

// TestPER0048ExemptMissing 真实劳务也必须有合法的个人原因。
func TestPER0048ExemptMissing(t *testing.T) {
	a, _ := arrival48(t)
	a.reader.call(t, movePath44, a.exemptTarget48(t, "LABOR", 999999), 409)
}

// TestPER0044ExemptLocal 同店免转占仍走一步审批，保留同一份工作。
func TestPER0044ExemptLocal(t *testing.T) {
	a, officer := arrival48(t)
	a.freeSource48(t)
	c := storeRoute15{"TRANSFER", true}
	target := c.target(t, a.transferEnv)
	target["relation"] = "LABOR"
	r := c.source(t, a.transferEnv, target)
	a.localPost44(t, r)
	// 同店沿用原工作，由终审直接交给执行人。
	sent := a.sentMove44(t, a.paidInput48(t, r, "co1"))
	ready := approvalConfirm(t, a.checker, approvalAction(sent, "APPROVE"))
	a.confirmMove44(t, officer, ready)
	a.checkSource48(t, true)
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	if db.HcmPerEmployment.Query().OnlyX(ctx).EmploymentNo != a.job || db.HcmPerSeat.Query().Where(u.State("USED")).OnlyX(ctx).SegmentNo != "own-segment" {
		t.Fatal("同店调岗未保留本工作或接收岗位未转实")
	}
}

// TestPER0044UsedToExempt 同店劳务换岗只退原实占，不预留新的单位。
func TestPER0044UsedToExempt(t *testing.T) {
	a, officer := arrival48(t)
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	db.HcmPerEmployment.UpdateOne(db.HcmPerEmployment.Query().OnlyX(ctx)).SetRelationKind("LABOR").AddVersion(1).ExecX(ctx)
	c := storeRoute15{"TRANSFER", true}
	target, ref := c.target(t, a.transferEnv), a.reason48(t)
	target["relation"], target["seatExempt"], target["exemptRef"] = "LABOR", true, ref
	r := c.source(t, a.transferEnv, target)
	a.policy(t, "APPROVAL", "own-seat", object{"bookId": fmt.Sprint(a.book.ID), "company": "co1", "store": "4001", "sourceKey": r["sourceKey"], "sourceVersion": "1",
		"segmentNo": "own-segment", "arrivalDate": r["effectiveOn"], "quota": "quota2", "unit": "", "share": "share1", "amount": "1", "reserve": false})
	a.localPosition44(t, "co1")
	// 同店直接终审，不能预留跨公司工号。
	sent := a.sentMove44(t, a.paidInput48(t, r, "co1"))
	ready := approvalConfirm(t, a.checker, approvalAction(sent, "APPROVE"))
	a.confirmMove44(t, officer, ready)
	a.checkSource48(t, false)
	a.checkExempt48(t, ref)
	if db.HcmPerNumberHold.Query().ExistX(ctx) {
		t.Fatal("同店换岗误领工号")
	}
}
