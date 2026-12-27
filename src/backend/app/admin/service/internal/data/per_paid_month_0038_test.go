// 已结月单发不能虚构一笔逐日原件，补差凭覆盖证明直接关联旧交接。
package data

import (
	"testing"

	"go-wind-admin/app/admin/service/internal/data/ent"
	h "go-wind-admin/app/admin/service/internal/data/ent/hcmperhandoff"
)

// paidMonth38 将原始离职月单发及实际回执独立存入专库。
func paidMonth38(t *testing.T, c *ent.Client) FollowupRequest {
	t.Helper()
	q := dailyRequest()
	q.Source.Kind = "PAID"
	paid := c.HcmPerHandoff.Create().SetTenantID(1).SetBookID(1).SetRevisionID(1).SetEmploymentID(31).SetKind("PAID").
		SetSourceItem(q.Source.Origin).SetPeriodKey("2028-02").SetState("CONFIRMED").SetReceiptRef("month-receipt").
		SetOwnerKey("hr").SetInstructionKey("month-paid").SetPayloadRef("original-month").SaveX(t.Context())
	q.Legacy = map[string]LegacyCoverage{"D20280224": {Handoff: paid.ID, Receipt: "month-receipt", Proof: "verified-day-24", State: "CLOSED"}}
	q.Change = &FollowupChange{Key: "adjust-24", Difference: "delta-24", PaidBasis: paid.ID}
	return q
}

// TestPER0038PaidMonth 两次同日补差的实际单发依据相同，前件独立逐日推进。
func TestPER0038PaidMonth(t *testing.T) {
	c, ctx := followupDatabase(t), t.Context()
	q := paidMonth38(t, c)
	first := mustFollowup(t, c, q)
	adjust := c.HcmPerHandoff.GetX(ctx, *first.HandoffID)
	if first.PriorID != nil || first.Edition != 1 || adjust.Kind != "ADJUST" || adjust.PriorID != nil || followupID(adjust.PaidBasisID) != q.Change.PaidBasis || adjust.PayloadRef != "delta-24" {
		t.Fatal("月件不是日版前件，首版只能补差")
	}
	// 原凭据重读不应再次产生交接。
	if mustFollowup(t, c, q).ID != first.ID {
		t.Fatal("重复补差")
	}
	laterMonth38(t, c, first, q)
}

// laterMonth38 新的差额接续上一笔已确认的实际日交接。
func laterMonth38(t *testing.T, c *ent.Client, first *ent.HcmPerFollowup, q FollowupRequest) {
	t.Helper()
	ctx := t.Context()
	second := correction(alreadySettled(t, c, first.ID), "later")
	second.Source.Kind, second.Legacy, second.Change.PaidBasis = "PAID", q.Legacy, q.Change.PaidBasis
	next := mustFollowup(t, c, second)
	got := c.HcmPerHandoff.GetX(ctx, *next.HandoffID)
	if followupID(got.PriorID) != *first.HandoffID || followupID(got.PaidBasisID) != q.Change.PaidBasis || got.Kind != "ADJUST" {
		t.Fatal("后续补差前件不符")
	}
	old := c.HcmPerHandoff.Query().Where(h.Kind("PAID")).OnlyX(ctx)
	if old.ID != q.Change.PaidBasis || old.PeriodKey != "2028-02" || old.FormatCode != "LEGACY" || old.FollowupID != nil {
		t.Fatal("原单发被改写")
	}
	reloadSeatGuard(t, followupFixtureConn(t, c))
}

// writeMonth38 沿用真实事务写四表，独立核对数据库延迟校验，不经仓储资格判断。
func writeMonth38(t *testing.T, c *ent.Client, q FollowupRequest) error {
	t.Helper()
	days, err := q.Source.Days(q.Period, q.Zone)
	if err != nil || len(days) != 1 {
		t.Fatal(err)
	}
	b := followupBatch{request: q}
	b.appendDay(&dailyFollowup{day: days[0]}, 0)
	return staffTransaction(t.Context(), c, func(tx *ent.Tx) error {
		_, err := b.save(t.Context(), tx)
		return err
	})
}

// TestPER0038PaidMonthGuard 错来源、错回执、缺当天依据仍拒绝，合法覆盖由提交和重装共同保障。
func TestPER0038PaidMonthGuard(t *testing.T) {
	c := followupDatabase(t)
	q := paidMonth38(t, c)
	for _, change := range wrongMonths38() {
		bad := q
		change(&bad)
		if _, err := registerDays(t.Context(), c, bad); err == nil {
			t.Fatal("仓储接受无对应原件的补差")
		}
		if err := writeMonth38(t, c, bad); err == nil {
			t.Fatal("数据库接受无对应原件的补差")
		}
	}
	// 不能因错误关联而拒绝所有合法月单发。
	if err := writeMonth38(t, c, q); err != nil {
		t.Fatal("已核日覆盖的月单发提交失败", err)
	}
	rejectOtherDay38(t, c)
	reloadSeatGuard(t, followupFixtureConn(t, c))
}

// rejectOtherDay38 已确认的新日件不能借同月覆盖例外跨日补差。
func rejectOtherDay38(t *testing.T, c *ent.Client) {
	t.Helper()
	q := dailyRequest()
	q.Source.Kind, q.Source.Origin = "PAID", "another-day-line"
	first := alreadySettled(t, c, mustFollowup(t, c, q).ID)
	q.Period.From, q.Period.Until = "2028-02-25", "2028-02-26"
	q.Change = &FollowupChange{Key: "wrong-day", Difference: "delta-25", PaidBasis: *first.HandoffID}
	if err := writeMonth38(t, c, q); err == nil {
		t.Fatal("新日单发被当成其他日的原件")
	}
}

// wrongMonths38 每次只改变一个核对依据。
func wrongMonths38() []func(*FollowupRequest) {
	return []func(*FollowupRequest){
		func(v *FollowupRequest) { v.Source.Origin = "different-line" },
		func(v *FollowupRequest) { v.Period.From, v.Period.Until = "2028-02-25", "2028-02-26" },
		func(v *FollowupRequest) {
			a := v.Legacy["D20280224"]
			a.Receipt = "wrong"
			v.Legacy = map[string]LegacyCoverage{"D20280224": a}
		},
	}
}
