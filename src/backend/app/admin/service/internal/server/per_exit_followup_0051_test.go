// 实际确认与逐日跟进使用同一来源，不可更换结论、责任人或投递号。
package server_test

import (
	"encoding/json"
	"fmt"
	ev "go-wind-admin/app/admin/service/internal/data/ent/hcmperevidence"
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

// finishDay51 收到下游实际确认后三张表同时结束，不让人工事项替代回执。
func (a *closing0017) finishDay51(t *testing.T, old *ent.HcmPerFollowup) {
	ctx := viewer.NewSystemViewerContext(t.Context())
	tx, err := a.db.Client.Tx(ctx)
	ensure(t, err)
	defer cleanup.Finish(tx.Rollback)
	ack := fmt.Sprintf("day-receipt-%d", old.ID)
	tx.HcmPerDelivery.Update().Where(d.FollowupID(old.ID)).SetState("SUCCESS").SetAttempt(1).SetReceiptKey(ack).SetReceiptRef(ack).AddVersion(1).ExecX(ctx)
	tx.HcmPerHandoff.UpdateOneID(*old.HandoffID).SetState("CONFIRMED").SetReceiptRef(ack).AddVersion(1).ExecX(ctx)
	tx.HcmPerFollowup.UpdateOneID(old.ID).SetClosedAt(time.Now()).SetStatus("CLOSED").AddVersion(1).ExecX(ctx)
	ensure(t, tx.Commit())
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
