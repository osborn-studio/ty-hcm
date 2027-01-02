// 真实两段预占转实后确认离职，不得遗留截止之后的整片。
package server_test

import (
	"context"
	"encoding/json"
	"go-wind-admin/app/admin/service/internal/data/ent"
	fr "go-wind-admin/app/admin/service/internal/data/ent/hcmflowrule"
	d "go-wind-admin/app/admin/service/internal/data/ent/hcmperdelivery"
	ev "go-wind-admin/app/admin/service/internal/data/ent/hcmperevidence"
	"os"
	"testing"
	"time"

	u "go-wind-admin/app/admin/service/internal/data/ent/hcmperseat"
	s "go-wind-admin/app/admin/service/internal/data/ent/hcmpersegment"
	"go-wind-admin/pkg/entgo/viewer"
)

// slicesExit51 从两段核准容量分别预留并实际入职，带着数据库席位保护送审离职。
func slicesExit51(t *testing.T) *closing0017 {
	t.Helper()
	a := prepareTermCatalog(t, exitCatalog53)
	guardSlices51(t, a.fixture)
	spec := onboardFixture(t, a.approvalEnv)
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	first := a.day
	catalog0032(t, db, 4001, first)
	row := a.completeEntryOn(t, true, first.Format(time.DateOnly))
	a.call(t, approvalPath+"publish", approvalRule(t, a.matchEnv, object{"mode": "PERSON", "personKey": "m2"}), 200)
	sent := approvalConfirm(t, a.reader, approvalAction(row, "SUBMIT"))
	// 使用原 0032 到岗断言核实两片均已转实。
	arrivalSlices0032(t, a.approvalEnv, spec, sent)
	a.job = db.HcmPerEmployment.Query().OnlyX(ctx).EmploymentNo
	a.day = first.AddDate(0, 0, 2)
	c := approvedExit0017(t, a)
	c.grantConfirm51(t)
	c.advanceSlice51(t, first)
	return c
}

// TestPER0051WholeSlice 截止之后的整片需留可追溯原件且不再占用原单位。
func TestPER0051WholeSlice(t *testing.T) {
	a := slicesExit51(t)
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	old := db.HcmPerSeat.Query().Where(u.ValidFrom(a.day), u.State("USED")).OnlyX(ctx)
	q := pendingAction(t, a.officer, entryAction(a.ready, "CONFIRM_EXIT"))
	a.officer.call(t, approvalPath+"change", q, 200)
	a.verifyWhole51(t, old)
	// 另一份工作的独立预留应可占用刚释放的相同额度单位。
	db.HcmPerSeat.Create().SetTenantID(old.TenantID).SetOriginBookID(old.OriginBookID).SetRevisionID(old.RevisionID).
		SetValidFrom(a.day).SetSegmentNo("other-work").SetQuotaKey(old.QuotaKey).SetUnitKey(old.UnitKey).SetOccupancyKey("other-use").
		SetShareKey("other-share").SetAmount(old.Amount).SetState("HELD").SetSliceNo(1).ExecX(ctx)
}

// advanceSlice51 正式改期后只推进核权时间，不改已核准的截止、代次和摘要。
func (a *closing0017) advanceSlice51(t *testing.T, today time.Time) {
	t.Helper()
	installPool0015(t, a.fixture)
	reasonVault0016(t, a.reader)
	perDirect(t, a.fixture, a.userID, "reschedule_exit")
	q := a.change52("RESCHEDULE_EXIT")
	q["exitChange"] = object{"lastDay": today.Format(time.DateOnly)}
	sent := approvalConfirm(t, a.reader, q)
	approvalConfirm(t, a.checker, approvalAction(sent, "APPROVE"))
	// 实际收权按新截止意图记录，旧代仍取消。
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	cut := db.HcmPerExitCurrent.Query().OnlyX(ctx)
	delivery := db.HcmPerDelivery.Query().Where(d.InstructionKey(*cut.CutKey)).OnlyX(ctx)
	a.day = today.AddDate(0, 0, 1)
	a.nextExitRule51(t)
	db.HcmTenantGuard.Intercept(exitClock51(delivery.NextAt.Add(time.Minute)))
	a.writeFixtureCut(t, cut, delivery, delivery.NextAt.Add(time.Minute))
}

// exitClock51 只调整本次独立测试企业锁后的核验时刻，版本和其他查询仍由主库返回。
func exitClock51(at time.Time) ent.Interceptor {
	return ent.InterceptFunc(func(next ent.Querier) ent.Querier {
		return ent.QuerierFunc(func(ctx context.Context, q ent.Query) (ent.Value, error) {
			v, err := next.Query(ctx, q)
			if rows, ok := v.([]struct {
				Version int64
				Stamp   time.Time
			}); ok && len(rows) == 1 {
				rows[0].Stamp = at
			}
			return v, err
		})
	})
}

// verifyWhole51 保存未退前期间，原记录只允许收成未占用任何一天的释放凭据。
func (a *closing0017) verifyWhole51(t *testing.T, old *ent.HcmPerSeat) {
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	r := db.HcmPerSeat.GetX(ctx, old.ID)
	if r.State != "RELEASED" || r.ValidUntil == nil || !r.ValidUntil.Equal(old.ValidFrom) || !r.ValidFrom.Equal(old.ValidFrom) || r.SegmentNo != old.SegmentNo || r.UnitKey != old.UnitKey || r.ReleaseRef == nil || r.ReleasedAt == nil || r.SupersededBy != nil || db.HcmPerEmployment.Query().OnlyX(ctx).ExitRef == nil {
		t.Fatal("整片未收成带依据的空期间")
	}
	a.verifyBefore51(t, old)
}

// verifyBefore51 退还时保存有限和开放上界。
func (a *closing0017) verifyBefore51(t *testing.T, old *ent.HcmPerSeat) {
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	proof := db.HcmPerEvidence.Query().Where(ev.RevisionID(a.row.ID), ev.EventKeyHasPrefix("EXIT_CONFIRM-")).OnlyX(ctx)
	var b struct{ Seats []*ent.HcmPerSeat }
	ensure(t, json.Unmarshal(proof.Basis, &b))
	for _, s := range b.Seats {
		if s.ID == old.ID && s.ValidFrom.Equal(old.ValidFrom) && s.Version == old.Version && s.State == "USED" && (s.ValidUntil == nil && old.ValidUntil == nil || s.ValidUntil != nil && old.ValidUntil != nil && s.ValidUntil.Equal(*old.ValidUntil)) {
			return
		}
	}
	t.Fatal("确认记录不能还原原占用期间")
}

// TestPER0051WholeRestore 撤销应从确认前的名额覆盖恢复，空片不算历史占用。
func TestPER0051WholeRestore(t *testing.T) {
	a := slicesExit51(t)
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	old := db.HcmPerSeat.Query().Where(u.ValidFrom(a.day), u.State("USED")).OnlyX(ctx)
	done := approvalConfirm(t, a.officer, entryAction(a.ready, "CONFIRM_EXIT"))
	a.verifyWhole51(t, old)
	grantExit53(t, a.fixture, a.userID, "restore_exit")
	perDirect(t, a.fixture, a.account, "restore_exit_approve")
	sent := approvalConfirm(t, a.reader, correction53(done, ""))
	approvalConfirm(t, a.checker, approvalAction(sent, "APPROVE"))
	next := db.HcmPerSeat.Query().Where(u.State("USED")).OnlyX(ctx)
	if next.ID == old.ID || next.UnitKey != old.UnitKey || !next.ValidFrom.Equal(old.ValidFrom) || next.ValidUntil != nil {
		t.Fatal("主岗未按原期间补回")
	}
}

// extraSlices51 受同一席位保护的有限兼岗，第二片在首次不在册日后才开始。
func (a *closing0017) extraSlices51(t *testing.T) *ent.HcmPerSeat {
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	p := db.HcmPerSegment.Query().Where(s.Kind("PRIMARY")).OnlyX(ctx)
	until, split := a.day.AddDate(0, 0, 4), a.day.AddDate(0, 0, 1)
	s := db.HcmPerSegment.Create().SetTenantID(p.TenantID).SetOriginBookID(p.OriginBookID).SetRevisionID(p.RevisionID).SetEmploymentID(p.EmploymentID).
		SetKind("PART_TIME").SetSegmentNo("extra").SetOrgID(p.OrgID).SetWorksiteKey(p.WorksiteKey).SetSiteZone(p.SiteZone).SetPositionKey("post2").
		SetShareKey("extra").SetFte("0.25").SetQuotaKey("extra-Q").SetOccupancyKey("extra-O").SetPayGroup(p.PayGroup).SetPayorKey(p.PayorKey).
		SetCurrency(p.Currency).SetProofRef("extra-proof").SetValidFrom(p.ValidFrom).SetValidUntil(until).SaveX(ctx)
	// 同一兼岗单位分两片，无重叠或空缺。
	seat := func(i int32, from, to time.Time) *ent.HcmPerSeatCreate {
		return db.HcmPerSeat.Create().SetTenantID(p.TenantID).SetOriginBookID(p.OriginBookID).SetRevisionID(p.RevisionID).SetSegmentID(s.ID).SetSegmentNo(s.SegmentNo).
			SetQuotaKey(s.QuotaKey).SetUnitKey("extra-U").SetOccupancyKey(s.OccupancyKey).SetShareKey(s.ShareKey).SetAmount("1").SetState("USED").SetSliceNo(i).SetValidFrom(from).SetValidUntil(to)
	}
	return db.HcmPerSeat.CreateBulk(seat(1, p.ValidFrom, split), seat(2, split, until)).SaveX(ctx)[1]
}

// TestPER0051WholePart 一片穿过截止，另一片全在截止后，确认和重放不得重复退还。
func TestPER0051WholePart(t *testing.T) {
	a := slicesExit51(t)
	old := a.extraSlices51(t)
	q := entryAction(a.ready, "CONFIRM_EXIT")
	approvalConfirm(t, a.officer, q)
	a.officer.call(t, approvalPath+"change", q, 200)
	a.verifyWhole51(t, old)
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	first := db.HcmPerSeat.Query().Where(u.SegmentNo(old.SegmentNo), u.SliceNo(1)).OnlyX(ctx)
	if first.ValidUntil == nil || !first.ValidUntil.Equal(a.day) || first.State != "RELEASED" || first.Version != 2 {
		t.Fatal("兼岗首片未按实际截止唯一释放")
	}
	db.HcmPerSeat.Create().SetTenantID(old.TenantID).SetOriginBookID(old.OriginBookID).SetRevisionID(old.RevisionID).
		SetValidFrom(a.day).SetSegmentNo("other-work").SetQuotaKey(old.QuotaKey).SetUnitKey(old.UnitKey).SetOccupancyKey("other-use").
		SetShareKey("other-share").SetAmount(old.Amount).SetState("HELD").SetSliceNo(1).ExecX(ctx)
}

// guardSlices51 旧协议夹具上单独安装 0009 席位增量。
func guardSlices51(t *testing.T, f *fixture) {
	installSeat0032(t, f)
	guard, _ := guardDB14(t, f)
	ddl, err := os.ReadFile("../data/migrations/per_seat_release.sql")
	ensure(t, err)
	_, err = guard.ExecContext(t.Context(), string(ddl))
	ensure(t, err)
}

// nextExitRule51 第二条审批规则从第一条的结束时刻接上，跨日申请在任何钟点都有规则可用。
func (a *closing0017) nextExitRule51(t *testing.T) {
	t.Helper()
	q := approvalRule(t, a.matchEnv, object{"mode": "PERSON", "personKey": "m2"})
	r := q["change"].(object)["rule"].(object)
	r["from"], r["until"] = a.exitRuleEnd51(t).Format(time.RFC3339), time.Now().AddDate(0, 0, 10).Format(time.RFC3339)
	a.call(t, exitPath+"publish", q, 200)
	a.joinedRules51(t)
}

// exitRuleEnd51 取当前最后一条离职规则的结束时刻，不按钟点另算。
func (a *closing0017) exitRuleEnd51(t *testing.T) time.Time {
	t.Helper()
	ctx := viewer.NewSystemViewerContext(t.Context())
	return a.db.Client.HcmFlowRule.Query().Where(fr.FormKey("exit")).Order(ent.Desc(fr.FieldValidUntil)).FirstX(ctx).ValidUntil
}

// joinedRules51 两条规则之间不能有空档。核权时刻落在空档里会被正确拒绝，用例就会只在某个钟点失败。
func (a *closing0017) joinedRules51(t *testing.T) {
	t.Helper()
	ctx := viewer.NewSystemViewerContext(t.Context())
	rows := a.db.Client.HcmFlowRule.Query().Where(fr.FormKey("exit")).Order(ent.Asc(fr.FieldValidFrom)).AllX(ctx)
	for i := 1; i < len(rows); i++ {
		if !rows[i].ValidFrom.Equal(rows[i-1].ValidUntil) {
			t.Fatal("前后两条离职审批规则没有接上", rows[i-1].ValidUntil, rows[i].ValidFrom)
		}
	}
}
