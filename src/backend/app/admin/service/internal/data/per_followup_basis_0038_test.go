// 月件只按核过的日覆盖处理，已确认单发与上一笔交接分别追溯。
package data

import (
	"testing"

	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperhandoff"
	"go-wind-admin/app/admin/service/internal/perstore"
)

// TestPER0038Legacy 月份无法证明逐日结清，不得据此整月重交。
func TestPER0038Legacy(t *testing.T) {
	c, q, ctx := followupDatabase(t), dailyRequest(), t.Context()
	h, err := c.HcmPerHandoff.Create().SetTenantID(1).SetBookID(1).SetRevisionID(1).SetEmploymentID(31).SetKind("SETTLEMENT").
		SetSourceItem(q.Source.Origin).SetPeriodKey("2028-02").SetState("CONFIRMED").SetReceiptRef("legacy-ack").
		SetOwnerKey("hr").SetInstructionKey("old-month").SetPayloadRef("old-ref").Save(ctx)
	if err != nil {
		t.Fatal(err)
	}
	q.Period.Until = "2028-02-26"
	if _, err = registerDays(ctx, c, q); err == nil {
		t.Fatal("日覆盖不明仍重交")
	}
	checkMonthProof(t, c, q, h.ID)
}

// checkMonthProof 旧月件已结的一天不再交，未结的一天仅发差异。
func checkMonthProof(t *testing.T, c *ent.Client, q FollowupRequest, id int64) {
	t.Helper()
	a := LegacyCoverage{Handoff: id, Receipt: "legacy-ack", Proof: "audit-24", State: "CLOSED"}
	q.Legacy = map[string]LegacyCoverage{"D20280224": a}
	if _, err := registerDays(t.Context(), c, q); err == nil {
		t.Fatal("缺一天仍推断余额")
	}
	a.State, a.Proof, a.Difference = "OPEN", "audit-25", "remain-25"
	q.Legacy["D20280225"] = a
	f := mustFollowup(t, c, q)
	// 月件不得被当成本账逐日工作前件。
	h, err := c.HcmPerHandoff.Get(t.Context(), followupID(f.HandoffID))
	if err != nil || h.PeriodKey != "D20280225" || h.PriorID != nil || h.PayloadRef != "remain-25" {
		t.Fatal("未按差额接续", err)
	}
}

// TestPER0038Adjustment 两次补差各指向最新前件，但原单发仍是第一笔。
func TestPER0038Adjustment(t *testing.T) {
	c, q := followupDatabase(t), dailyRequest()
	q.Source.Kind = "PAID"
	first := alreadySettled(t, c, mustFollowup(t, c, q).ID)
	paid := followupID(first.HandoffID)
	if h, err := c.HcmPerHandoff.Get(t.Context(), paid); err != nil || h.Kind != "PAID" {
		t.Fatal("缺原单发", err)
	}
	// 不能拿不存在的交接或另一份单发当作本项凭据。
	a := correction(first, "a")
	a.Source.Kind = "PAID"
	a.Change.PaidBasis = paid + 10
	if _, err := registerDays(t.Context(), c, a); err == nil {
		t.Fatal("未核原单发")
	}
	a.Change.PaidBasis = paid
	second := alreadySettled(t, c, mustFollowup(t, c, a).ID)
	checkAdjustment(t, c, second, paid)
}

// checkAdjustment 交接版本前件与实际单发依据不同。
func checkAdjustment(t *testing.T, c *ent.Client, second *ent.HcmPerFollowup, paid int64) {
	t.Helper()
	b := correction(second, "b")
	b.Source.Kind = "PAID"
	b.Change.PaidBasis = *second.HandoffID
	if _, err := registerDays(t.Context(), c, b); err == nil {
		t.Fatal("将补差当单发")
	}
	b.Change.PaidBasis = paid
	// 校验第三版交接仍指向第一笔单发。
	third := mustFollowup(t, c, b)
	checkLink(t, c, second, third)
	got, err := c.HcmPerHandoff.Query().Where(hcmperhandoff.ID(*third.HandoffID)).Only(t.Context())
	if err != nil || got.Kind != "ADJUST" || followupID(got.PaidBasisID) != paid {
		t.Fatal("补差未追原件", err)
	}
}

// TestPER0038Note 人工说明只追加证据，重试不能另起版本或投递。
func TestPER0038Note(t *testing.T) {
	c, q, ctx := followupDatabase(t), dailyRequest(), t.Context()
	q.Target = ""
	f := mustFollowup(t, c, q)
	for range 2 {
		err := staffTransaction(ctx, c, func(tx *ent.Tx) error {
			return AddFollowupNote(ctx, tx, FollowupNote{Tenant: 1, Book: 1, Followup: f.ID, Actor: q.Actor, Key: "supplement", Proof: "text-ref"})
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	checkNote(t, c, f)
}

// checkNote 说明和初始凭据各一份。
func checkNote(t *testing.T, c *ent.Client, f *ent.HcmPerFollowup) {
	t.Helper()
	ctx := t.Context()
	if n, err := c.HcmPerEvidence.Query().Count(ctx); err != nil || n != 2 {
		t.Fatal("补说明丢失或重复", err)
	}
	if found, err := c.HcmPerDelivery.Query().Exist(ctx); err != nil || found {
		t.Fatal("补说明造单", err)
	}
	got, err := c.HcmPerFollowup.Query().Only(ctx)
	if err != nil || got.Version != f.Version || got.Edition != 1 {
		t.Fatal("补说明改结论", err)
	}
}

// TestPER0038Invalid 验证稳定类别不能借载荷改为已付补差。
func TestPER0038Invalid(t *testing.T) {
	c, q := followupDatabase(t), dailyRequest()
	for _, kind := range []string{"ADJUST", "not-known"} {
		q.Source.Kind = kind
		if _, err := registerDays(t.Context(), c, q); err == nil {
			t.Fatal("来源类别未核", kind)
		}
	}
	if perstore.FollowupRef(" ") {
		t.Fatal("空凭据")
	}
}
