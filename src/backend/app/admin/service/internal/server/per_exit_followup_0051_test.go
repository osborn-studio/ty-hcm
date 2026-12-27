// 实际确认与逐日跟进使用同一来源，不可更换结论、责任人或投递号。
package server_test

import (
	"encoding/json"
	"fmt"
	jb "go-wind-admin/app/admin/service/internal/data/ent/hcmperemployment"
	ev "go-wind-admin/app/admin/service/internal/data/ent/hcmperevidence"
	idn "go-wind-admin/app/admin/service/internal/data/ent/hcmperidentifier"
	"testing"
	"time"

	"go-wind-admin/app/admin/service/internal/cleanup"
	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmdirectgrant"
	d "go-wind-admin/app/admin/service/internal/data/ent/hcmperdelivery"
	f "go-wind-admin/app/admin/service/internal/data/ent/hcmperfollowup"
	h "go-wind-admin/app/admin/service/internal/data/ent/hcmperhandoff"
	r "go-wind-admin/app/admin/service/internal/data/ent/hcmrevision"
	"go-wind-admin/app/admin/service/internal/orgfacts"
	"go-wind-admin/app/admin/service/internal/perstore"
	"go-wind-admin/pkg/entgo/viewer"
)

// TestPER0051OriginalItems P14 同一份核准清单包含已付、争议和待查旧指令。
func TestPER0051OriginalItems(t *testing.T) {
	a := setupTermCatalog(t, exitCatalog51)
	items := exitList()
	items[0]["state"] = "CHECKING"
	items[4]["owner"] = "m2"
	items = append(items, object{"kind": "PAID", "item": "paid-before", "period": "2026-12", "owner": "hr", "proof": "paid-proof", "state": "CONFIRMED", "receipt": "one-pay"})
	c := a.confirmItems51(t, items)
	q := entryAction(c.ready, "CONFIRM_EXIT")
	approvalConfirm(t, c.officer, q)
	c.officer.call(t, approvalPath+"change", q, 200)
	c.checkMonthly51(t)
}

// confirmItems51 只更换原批准清单，其他路径与实际离职相同。
func (a *termEnv) confirmItems51(t *testing.T, items []object) *closing0017 {
	originalUse0033(t, a)
	agent := a.approvalAgent(t, "confirm_exit")
	perDirect(t, a.fixture, a.userID, "exit")
	perDirect(t, a.fixture, a.account, "exit_approve")
	a.allowPeriod(t, "", "")
	a.call(t, exitPath+"publish", approvalRule(t, a.matchEnv, object{"mode": "PERSON", "personKey": "m2"}), 200)
	row := a.reader.call(t, exitPath+"create", a.exitSource(t, items), 200)
	sent := approvalConfirm(t, a.reader, approvalAction(row, "SUBMIT"))
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	c := &closing0017{termEnv: a, officer: agent, row: db.HcmRevision.Query().Where(r.FormKey("exit")).OnlyX(ctx)}
	c.registerAs(t, "EXIT")
	c.ready = approvalConfirm(t, a.checker, approvalAction(sent, "APPROVE"))
	c.actualCut51(t)
	return c
}

// checkMonthly51 明确指定成员优先，缺省负责人是当前经办；无逐日凭据不能造逐日明细。
func (a *closing0017) checkMonthly51(t *testing.T) {
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	pay := db.HcmPerFollowup.Query().Where(f.Kind("PAY")).OnlyX(ctx)
	key, err := (perstore.FollowupSource{TenantID: 1, Episode: pay.EpisodeKey, Kind: "PAY", Origin: "ref-SETTLEMENT"}).ItemKey()
	ensure(t, err)
	if pay.ItemKey != key || pay.OriginLineKey != "ref-SETTLEMENT" || pay.OwnerMember != a.row.OwnerMemberID || pay.FromDay != nil || pay.Status != "VERIFY" {
		t.Fatal("工资结清不再能按原事项核查")
	}
	dispute := db.HcmPerFollowup.Query().Where(f.Kind("DISPUTE")).OnlyX(ctx)
	checker := db.HcmDirectGrant.Query().Where(hcmdirectgrant.ItemID("per.exit_approve")).OnlyX(ctx)
	if dispute.OwnerMember != checker.MembershipID || dispute.OriginLineKey != "ref-DISPUTE" {
		t.Fatal("丢失争议负责人或来源")
	}
	// 只按旧指令查待核，已付不再生成另一待办。
	if db.HcmPerHandoff.Query().CountX(ctx) != 8 || db.HcmPerFollowup.Query().Where(f.KindIn("SCHEDULE", "PAID")).ExistX(ctx) || db.HcmPerDelivery.Query().CountX(ctx) != 1 {
		t.Fatal("待核或已付被当成新任务")
	}
	if db.HcmPerHandoff.Query().Where(h.Kind("SCHEDULE")).OnlyX(ctx).State != "CHECKING" || *db.HcmPerHandoff.Query().Where(h.Kind("PAID")).OnlyX(ctx).ReceiptRef != "one-pay" {
		t.Fatal("原交接结论被改写")
	}
}

// TestPER0051DailyChain 先交接并逐日确认，离职后两次更正同日，同键只查第一笔。
func TestPER0051DailyChain(t *testing.T) {
	a := setupTermCatalog(t, exitCatalog51)
	items := exitList()
	items[6]["period"] = a.day.Format("2006-01")
	c := a.confirmItems51(t, items)
	q := c.dailyPay51(t)
	base := c.registerDay51(t, q)
	c.finishDay51(t, base)
	cmd := entryAction(c.ready, "CONFIRM_EXIT")
	approvalConfirm(t, c.officer, cmd)
	c.officer.call(t, approvalPath+"change", cmd, 200)
	c.checkDaily51(t, base, q)
}

// dailyPay51 原交接及离职日使用相同的工作和来源号。
func (a *closing0017) dailyPay51(t *testing.T) data.FollowupRequest {
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	job := db.HcmPerEmployment.Query().OnlyX(ctx)
	person := db.HcmPerPerson.Query().OnlyX(ctx)
	episode := fmt.Sprintf("WORK.%d", job.ID)
	if job.EpisodeKey != nil {
		episode = *job.EpisodeKey
	}
	actor := data.FollowupActor{Member: a.row.OwnerMemberID, Binding: a.row.OwnerBindingID, Key: "m1", Command: db.HcmCommand.Query().FirstIDX(ctx)}
	return data.FollowupRequest{Source: perstore.FollowupSource{TenantID: 1, Episode: episode, Kind: "PAY", Origin: "ref-SETTLEMENT"}, BookID: 1, CaseID: a.row.CaseID, RevisionID: a.row.ID, Company: job.EmployerKey, Subject: person.PersonKey, EmploymentID: job.ID, OwnerMember: db.HcmDirectGrant.Query().Where(hcmdirectgrant.ItemID("per.exit_approve")).OnlyX(ctx).MembershipID, Period: orgfacts.Period{From: a.day.Format(time.DateOnly), Until: a.day.AddDate(0, 0, 1).Format(time.DateOnly)}, Zone: a.book.TimeZone, Proof: "day-proof", Target: "payroll", Actor: actor, At: time.Now()}
}

// registerDay51 使用实际交接写入路径，事务完整落库。
func (a *closing0017) registerDay51(t *testing.T, q data.FollowupRequest) *ent.HcmPerFollowup {
	t.Helper()
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	tx, err := db.Tx(ctx)
	ensure(t, err)
	defer cleanup.Finish(tx.Rollback)
	ids, err := data.RegisterFollowups(ctx, tx, q)
	ensure(t, err)
	ensure(t, tx.Commit())
	return db.HcmPerFollowup.GetX(ctx, ids[0])
}

// finishDay51 领取原日件，再由独立事务按真实回执处理器确认。
func (a *closing0017) finishDay51(t *testing.T, old *ent.HcmPerFollowup) {
	t.Helper()
	a.closeDay51(t, a.claimDay51(t, old.ID), a.dailyPay51(t).Actor)
}

// claimDay51 本地只领取一笔，外部接收端用合成凭据。
func (a *closing0017) claimDay51(t *testing.T, id int64) data.DeliveryLease {
	t.Helper()
	ctx := viewer.NewSystemViewerContext(t.Context())
	tx, err := a.db.Client.Tx(ctx)
	ensure(t, err)
	defer cleanup.Finish(tx.Rollback)
	q := data.DeliveryClaim{DeliveryID: data.DeliveryID{Tenant: 1, Book: 1, Followup: id}, At: time.Now(), Until: time.Now().Add(10 * time.Minute), Authorized: true, CanQuery: true, Deduplicates: true}
	l, err := data.ClaimDelivery(ctx, tx, q)
	ensure(t, err)
	if l.Action != "SEND" {
		t.Fatal("原指令未领取", l.Action)
	}
	ensure(t, tx.Commit())
	return l
}

// closeDay51 同键同回执只回查原件。
func (a *closing0017) closeDay51(t *testing.T, l data.DeliveryLease, actor data.FollowupActor) {
	t.Helper()
	key := fmt.Sprintf("day-receipt-%d", l.Followup)
	r := data.DeliveryAnswer{At: time.Now(), Actor: actor, Trusted: true, Authorized: true, Receipt: perstore.DeliveryReceipt{Line: l.Line, Attempt: l.Attempt, Key: key, Ref: key, Result: "CLOSED"}}
	if a.ackDay51(t, l, r) != "CLOSED" || a.ackDay51(t, l, r) != "REPLAY" {
		t.Fatal("逐日回执或重放错误")
	}
}

// ackDay51 回执在领取事务之外提交。
func (a *closing0017) ackDay51(t *testing.T, l data.DeliveryLease, r data.DeliveryAnswer) string {
	t.Helper()
	ctx := viewer.NewSystemViewerContext(t.Context())
	tx, err := a.db.Client.Tx(ctx)
	ensure(t, err)
	defer cleanup.Finish(tx.Rollback)
	out, err := data.ApplyDeliveryReceipt(ctx, tx, l, r)
	ensure(t, err)
	ensure(t, tx.Commit())
	return out.Action
}

// checkDaily51 使用真正的原交接前件和版本。
func (a *closing0017) checkDaily51(t *testing.T, base *ent.HcmPerFollowup, q data.FollowupRequest) {
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	if db.HcmPerHandoff.Query().Where(h.Kind("SETTLEMENT")).CountX(ctx) != 1 || db.HcmPerFollowup.Query().Where(f.KindIn("PAY", "SETTLEMENT")).CountX(ctx) != 1 {
		t.Fatal("已有逐日结清仍重开月件")
	}
	first := dayChange51(db.HcmPerFollowup.GetX(ctx, base.ID), q, "first")
	next := a.registerDay51(t, first)
	a.finishDay51(t, next)
	last := a.registerDay51(t, dayChange51(db.HcmPerFollowup.GetX(ctx, next.ID), q, "second"))
	if a.registerDay51(t, first).ID != next.ID || *last.PriorID != next.ID || last.Edition != 3 || last.OwnerMember != base.OwnerMember {
		t.Fatal("逐日更正重复采用或前件错位")
	}
	// 只给出本次差异，原已结结论不改。
	row := db.HcmPerHandoff.GetX(ctx, *last.HandoffID)
	if row.PayloadRef != "delta-second" || *row.PriorID != *next.HandoffID || db.HcmPerDelivery.Query().Where(d.Kind("HANDOFF")).CountX(ctx) != 3 {
		t.Fatal("补差未指向已确认日件")
	}
}

// dayChange51 更正指向当前已办明细，不沿用原金额。
func dayChange51(prev *ent.HcmPerFollowup, q data.FollowupRequest, key string) data.FollowupRequest {
	q.Proof = "proof-" + key
	q.Change = &data.FollowupChange{Prior: prev.ID, Edition: prev.Edition, Version: prev.Version, Key: key, Difference: "delta-" + key}
	return q
}

// TestPER0053AdoptedDay 实际补回只登记已核日的差异引用，不改旧回执、不向薪酬重交。
func TestPER0053AdoptedDay(t *testing.T) {
	a := setupTermCatalog(t, exitCatalog53)
	items := exitList()
	items[6]["period"] = a.day.Format("2006-01")
	c := a.confirmItems51(t, items)
	q := c.dailyPay51(t)
	base := c.registerDay51(t, q)
	c.finishDay51(t, base)
	done := approvalConfirm(t, c.officer, entryAction(c.ready, "CONFIRM_EXIT"))
	// 原日已采用，在恢复证据中只记依据，不重发下游。
	installPool0015(t, a.fixture)
	reasonVault0016(t, a.reader)
	grantExit53(t, a.fixture, a.userID, "restore_exit")
	perDirect(t, a.fixture, a.account, "restore_exit_approve")
	sent := approvalConfirm(t, a.reader, correction53(done, ""))
	approve := approvalAction(sent, "APPROVE")
	approvalConfirm(t, a.checker, approve)
	a.checker.call(t, approvalPath+"change", approve, 200)
	c.adoptedOnce53(t, base)
}

// adoptedOnce53 逐日差异只引用真实采用版和对应回执。
func (a *closing0017) adoptedOnce53(t *testing.T, base *ent.HcmPerFollowup) {
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	record := db.HcmPerEvidence.Query().Where(ev.EventKeyHasPrefix("EXIT_RESTORE-")).OnlyX(ctx)
	var proof struct {
		AppliedDays []struct {
			ID           int64
			Day, Receipt string
		}
	}
	// 同一日只采用一次，不能按整个月推断。
	ensure(t, json.Unmarshal(record.Basis, &proof))
	if len(proof.AppliedDays) != 1 || proof.AppliedDays[0].ID != base.ID || proof.AppliedDays[0].Day != a.day.Format(time.DateOnly) || proof.AppliedDays[0].Receipt != fmt.Sprintf("day-receipt-%d", base.ID) {
		t.Fatal("未按实际结清日登记差异依据")
	}
	if db.HcmPerDelivery.Query().Where(d.Kind("HANDOFF")).CountX(ctx) != 1 || db.HcmPerHandoff.Query().Where(h.Kind("ADJUST")).ExistX(ctx) {
		t.Fatal("恢复重复交接或虚构了补差")
	}
}

// TestPER0051LateReceipt P13、P14 建立另一公司工作后收到前一天回执，不能覆盖次日两笔更正。
func TestPER0051LateReceipt(t *testing.T) {
	a := setupTermCatalog(t, exitCatalog51)
	items := exitList()
	items[6]["period"] = a.day.Format("2006-01")
	c := a.confirmItems51(t, items)
	q := c.dailyPay51(t)
	yesterday := q
	yesterday.Period = orgfacts.Period{From: a.day.AddDate(0, 0, -1).Format(time.DateOnly), Until: q.Period.From}
	prev := c.registerDay51(t, yesterday)
	lease := c.claimDay51(t, prev.ID)
	base := c.registerDay51(t, q)
	c.finishDay51(t, base)
	// 先确认并提交次日的两次更正，旧日件仍在途中。
	approvalConfirm(t, c.officer, entryAction(c.ready, "CONFIRM_EXIT"))
	latest := c.changeTwice51(t, q, base)
	c.exitOther(t)
	c.closeDay51(t, lease, q.Actor)
	c.verifyLate51(t, prev, latest)
}

// changeTwice51 两次独立更正各自指向最后确认件。
func (a *closing0017) changeTwice51(t *testing.T, q data.FollowupRequest, base *ent.HcmPerFollowup) *ent.HcmPerFollowup {
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	first := a.registerDay51(t, dayChange51(db.HcmPerFollowup.GetX(ctx, base.ID), q, "first"))
	a.finishDay51(t, first)
	return a.registerDay51(t, dayChange51(db.HcmPerFollowup.GetX(ctx, first.ID), q, "second"))
}

// verifyLate51 原工作结束，新工作与永久人号不变；旧日已结、次日更正仍在途。
func (a *closing0017) verifyLate51(t *testing.T, prev, latest *ent.HcmPerFollowup) {
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	old := db.HcmPerEmployment.Query().Where(jb.EmployerKey("co1")).OnlyX(ctx)
	job := db.HcmPerEmployment.Query().Where(jb.EmployerKey("co2")).OnlyX(ctx)
	a.exitNumber0030(t, old)
	checkTrialJob(t, a.termEnv)
	if old.PersonID != job.PersonID || old.ID == job.ID || job.ValidUntil != nil || !db.HcmPerIdentifier.Query().Where(idn.Kind("STAFF"), idn.PersonID(job.PersonID), idn.ValueKey("0008")).ExistX(ctx) {
		t.Fatal("首次异司入职未按同档案另立工作、发新号")
	}
	// 跨日旧回执不能把另一日的未结更正一并关闭。
	first := db.HcmPerFollowup.GetX(ctx, prev.ID)
	last := db.HcmPerFollowup.GetX(ctx, latest.ID)
	if first.ItemKey != prev.ItemKey || first.Status != "CLOSED" || first.ClosedAt == nil || last.Edition != 3 || last.Version != latest.Version || last.ClosedAt != nil || last.Status != latest.Status || db.HcmPerDelivery.Query().Where(d.Kind("HANDOFF")).CountX(ctx) != 4 {
		t.Fatal("旧回执冲销了次日更正或提前结清")
	}
}
