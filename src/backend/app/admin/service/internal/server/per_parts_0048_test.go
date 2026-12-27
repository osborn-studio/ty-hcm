// 已生效兼岗随原雇佣截止，提前结束的段、支援和未获准的免占不混入释放。
package server_test

import (
	"crypto/rand"
	"crypto/sha256"
	"fmt"
	"testing"
	"time"

	"go-wind-admin/app/admin/service/internal/data/ent"
	b "go-wind-admin/app/admin/service/internal/data/ent/hcmperbasis"
	u "go-wind-admin/app/admin/service/internal/data/ent/hcmperseat"
	j "go-wind-admin/app/admin/service/internal/data/ent/hcmpersegment"
	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/pkg/entgo/viewer"
)

// arrivalTeam48 免占原因用和服务端登记一致的企业密钥。
type arrivalTeam48 struct {
	*transferEnv
	reason *per.Envelope
}

// arrival48 原公司已实际到岗，调入方独立核准，只有执行人可以确认。
func arrival48(t *testing.T) (*arrivalTeam48, *fixture) {
	t.Helper()
	a := transferSetup(t, true)
	officer := a.recoveryAgent(t)
	officer = perLoginHTTP(t, a.fixture, officer.login)
	a.allowPeriod(t, "", "")
	keys := moveVault47(t, a.reader, a.checker, officer)
	a.seedTransferPay48(t, keys.Reader(1, "SALARY", 1))
	seedMatrix12(t, a.approvalEnv, "co2")
	installPool0015(t, a.fixture)
	return &arrivalTeam48{a, keys.Reader(1, "EXEMPT_REASON", 2)}, officer
}

// transferInput48 用当前有效工作及独立批准的接收目标提交。
func (a *transferEnv) transferInput48(t *testing.T, target object) object {
	t.Helper()
	q := a.moveInput44(t, 0)
	q["kind"], q["targetKey"], q["targetVersion"] = "TRANSFER", target["sourceKey"], target["sourceVersion"]
	return q
}

// approveArrival48 真实调入在送审时预留接收工号和岗位。
func (a *transferEnv) approveArrival48(t *testing.T, q object) object {
	t.Helper()
	draft := a.reader.call(t, movePath44, q, 200)
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	d := db.HcmPerDocket.Query().OnlyX(ctx)
	p := db.HcmPerPerson.Query().OnlyX(ctx)
	series0037(t, a.approvalEnv, db.HcmRevision.GetX(ctx, d.RevisionID), "co2")
	receiving0033(t, a)
	originalUse0033(t, a.termEnv)
	sent := approvalConfirm(t, a.reader, approvalAction(draft, "SUBMIT"))
	a.transferSlots0033(t, d, p)
	received := a.receiveMove0033(t, d, p, sent)
	return approvalConfirm(t, a.checker, approvalAction(received, "APPROVE"))
}

// reason48 合成资料按员工独立密封，不向请求提供原因明文。
func (a *arrivalTeam48) reason48(t *testing.T) int64 {
	t.Helper()
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	person := db.HcmPerPerson.Query().OnlyX(ctx)
	v := a.reason
	ref := per.SecretRef{Tenant: 1, UID: rand.Text(), Item: "EXEMPT_REASON", Version: v.Version()}
	raw, err := v.Seal(ref, []byte("合成劳务免占审批依据"))
	ensure(t, err)
	return db.HcmPerSecret.Create().SetTenantID(1).SetPersonID(person.ID).SetUID(ref.UID).SetItem(ref.Item).
		SetKeyVersion(ref.Version).SetCipher(raw).SetDigest(fmt.Sprintf("%x", sha256.Sum256(raw))).SaveX(ctx).ID
}

// extra48 真实到岗后补一条已有兼岗事实，涵盖有限、开放及免占三种情况。
func (a *arrivalTeam48) extra48(t *testing.T, kind string, end *time.Time) *ent.HcmPerSegment {
	t.Helper()
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	main := db.HcmPerSegment.Query().Where(j.Kind("PRIMARY")).OnlyX(ctx)
	row := db.HcmPerSegment.Create().SetTenantID(1).SetOriginBookID(1).SetRevisionID(main.RevisionID).SetEmploymentID(main.EmploymentID).
		SetSegmentNo("part-" + kind).SetKind("PART_TIME").SetOrgID(4001).SetWorksiteKey(main.WorksiteKey).SetSiteZone(main.SiteZone).
		SetValidFrom(main.ValidFrom).SetNillableValidUntil(end).SetPositionKey("position-" + kind).SetQuotaKey("quota-" + kind).SetOccupancyKey("occ-" + kind).
		SetShareKey("share-" + kind).SetFte("0.25").SetPayGroup(main.PayGroup).SetPayorKey(main.PayorKey).SetCurrency(main.Currency).SetProofRef("approved-" + kind)
	// 仅劳务免占，支援不得冒充兼岗。
	if kind == "free" {
		db.HcmPerEmployment.UpdateOneID(main.EmploymentID).SetRelationKind("LABOR").ExecX(ctx)
		row.SetSeatExempt(true).SetExemptRef(a.reason48(t))
	}
	if kind == "loan" {
		row.SetKind("SECONDMENT").SetParentID(main.ID).SetShareKey(main.ShareKey).SetFte(main.Fte)
	}
	post := row.SaveX(ctx)
	a.extraEvidence48(t, post)
	return post
}

// extraEvidence48 依据和实占分别按各自原终点登记，免占不伪造席位。
func (a *transferEnv) extraEvidence48(t *testing.T, p *ent.HcmPerSegment) {
	t.Helper()
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	rows := []*ent.HcmPerBasisCreate{}
	for _, kind := range []string{"ORG", "POSITION", "QUOTA", "PAY_GROUP", "COST", "RESPONSIBILITY"} {
		raw, digest := digestSpec(t, object{"relation": "LABOR", "segmentNo": p.SegmentNo, "seatExempt": p.SeatExempt, "exemptRef": p.ExemptRef})
		rows = append(rows, db.HcmPerBasis.Create().SetTenantID(1).SetOriginBookID(1).SetRevisionID(p.RevisionID).SetSegmentID(p.ID).
			SetKind(kind).SetObjectKey(p.QuotaKey).SetSourceKey(p.SegmentNo).SetSourceVersion(1).SetEvidence(p.ProofRef).SetFacts(raw).SetDigest(digest).
			SetValidFrom(p.ValidFrom).SetNillableValidUntil(p.ValidUntil))
	}
	db.HcmPerBasis.CreateBulk(rows...).ExecX(ctx)
	// 单位编号允许在不同名额内重复。
	if p.SeatExempt || p.Kind == "SECONDMENT" {
		return
	}
	db.HcmPerSeat.Create().SetTenantID(1).SetOriginBookID(1).SetRevisionID(p.RevisionID).SetSegmentID(p.ID).SetSegmentNo(p.SegmentNo).
		SetQuotaKey(p.QuotaKey).SetUnitKey("1").SetShareKey(p.ShareKey).SetOccupancyKey(p.OccupancyKey).SetAmount("1").SetState("USED").
		SetValidFrom(p.ValidFrom).SetNillableValidUntil(p.ValidUntil).ExecX(ctx)
}

// TestPER0048CloseParts 同时关闭有效兼岗与依据，历史已结束的原样保留。
func TestPER0048CloseParts(t *testing.T) {
	a, officer := arrival48(t)
	earlier, later := a.day.AddDate(0, 0, -1), a.day.AddDate(0, 0, 3)
	active := a.extra48(t, "active", nil)
	finite := a.extra48(t, "finite", &later)
	ended := a.extra48(t, "ended", &earlier)
	ready := a.approveArrival48(t, a.paidInput48(t, a.source(t, "co2", a.day), "co2"))
	a.checkPart48(t, active, false)
	if approvalConfirm(t, officer, entryAction(ready, "DISPATCH"))["execution"] != "APPLIED" {
		t.Fatal("调入未落账")
	}
	a.checkPart48(t, active, true)
	a.checkPart48(t, finite, true)
	a.checkPart48(t, ended, false)
	// P69、原20 新雇主首段只有主职，不自动转入原兼岗。
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	next := db.HcmPerSegment.Query().Where(j.ValidUntilIsNil()).OnlyX(ctx)
	if next.Kind != "PRIMARY" || next.EmploymentID == active.EmploymentID || db.HcmPerSegment.Query().Where(j.EmploymentID(next.EmploymentID)).CountX(ctx) != 1 {
		t.Fatal("新公司自动承接原有兼岗")
	}
}

// TestPER0048FreePart 免占兼岗只结束依据，不能产生虚构的实占释放。
func TestPER0048FreePart(t *testing.T) {
	a, officer := arrival48(t)
	p := a.extra48(t, "free", nil)
	ready := a.approveArrival48(t, a.paidInput48(t, a.source(t, "co2", a.day), "co2"))
	if approvalConfirm(t, officer, entryAction(ready, "DISPATCH"))["execution"] != "APPLIED" {
		t.Fatal("免占兼岗阻止合法调入")
	}
	a.checkPart48(t, p, true)
}

// TestPER0048PartsRollback 末端审计失败保留兼岗、实占、责任和原工作。
func TestPER0048PartsRollback(t *testing.T) {
	a, officer := arrival48(t)
	p := a.extra48(t, "active", nil)
	ready := a.approveArrival48(t, a.paidInput48(t, a.source(t, "co2", a.day), "co2"))
	fail := failOnboardAudit(a.approvalEnv)
	out := approvalConfirm(t, officer, entryAction(ready, "DISPATCH"))
	if !fail.Load() || out["execution"] != "CHECKING" {
		t.Fatal("审计失败未回滚")
	}
	a.checkPart48(t, p, false)
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	if db.HcmPerEmployment.Query().OnlyX(ctx).ValidUntil != nil || db.HcmPerSeat.Query().Where(u.State("HELD")).CountX(ctx) != 1 {
		t.Fatal("原工作或接收预留错误")
	}
}

// TestPER0048KeepLoan 在途支援不得当作普通兼岗自动结束。
func TestPER0048KeepLoan(t *testing.T) {
	a, _ := arrival48(t)
	later := a.day.AddDate(0, 0, 2)
	p := a.extra48(t, "loan", &later)
	a.reader.call(t, movePath44, a.paidInput48(t, a.source(t, "co2", a.day), "co2"), 409)
	a.checkPart48(t, p, false)
}

// checkPart48 同一段的依据和实占都须跟随其最终有效期。
func (a *transferEnv) checkPart48(t *testing.T, p *ent.HcmPerSegment, closed bool) {
	t.Helper()
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	post := db.HcmPerSegment.GetX(ctx, p.ID)
	end, version := p.ValidUntil, p.Version
	if closed {
		end, version = &a.day, p.Version+1
	}
	if post.Version != version || !sameEnd48(post.ValidUntil, end) {
		t.Fatal("兼岗结束日期或版本错误")
	}
	// 同期全部核准依据必须一起结束或保留。
	facts := db.HcmPerBasis.Query().Where(b.SegmentID(p.ID)).AllX(ctx)
	if len(facts) != 6 {
		t.Fatal("兼岗依据缺失")
	}
	for _, r := range facts {
		if !sameEnd48(r.ValidUntil, end) {
			t.Fatal("兼岗依据截止错误")
		}
	}
	a.checkPartSeat48(t, p, closed, end)
}

// checkPartSeat48 免占和派出支援都不单独占名额。
func (a *transferEnv) checkPartSeat48(t *testing.T, p *ent.HcmPerSegment, closed bool, end *time.Time) {
	t.Helper()
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	state := "USED"
	if closed {
		state = "RELEASED"
	}
	seats := db.HcmPerSeat.Query().Where(u.SegmentID(p.ID)).AllX(ctx)
	if p.SeatExempt || p.Kind == "SECONDMENT" {
		if len(seats) != 0 {
			t.Fatal("虚构实占")
		}
		return
	}
	// 核对唯一占用的原止日和真实释放时刻。
	if len(seats) != 1 || seats[0].State != state || !sameEnd48(seats[0].ValidUntil, end) || (seats[0].ReleasedAt != nil) != closed {
		t.Fatal("实占未随兼岗同笔截止")
	}
}

// sameEnd48 开放结束日单独核对。
func sameEnd48(a, b *time.Time) bool {
	return a == nil && b == nil || a != nil && b != nil && a.Equal(*b)
}
