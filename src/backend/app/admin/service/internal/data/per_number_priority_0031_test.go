// 核清沿用及旧单补留都先于受理新申请，不能把他人的工号当本人旧号。
package data

import (
	"testing"

	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmpernumberhold"
	"go-wind-admin/app/admin/service/internal/perstore"
)

// TestPER0031Reuse 已无可发号，仍可沿用本人已核原号。人工拼来的旧号不能借用。
func TestPER0031Reuse(t *testing.T) {
	c, ctx := prepareNumbers(t, 99999), t.Context()
	q, claim := newApplication(1, "TRANSFER"), archiveClaim()
	q.Lookup.Rehire, q.Lookup.CanRead = true, true
	q.Lookup.History = []perstore.StaffWork{{TenantID: 1, Company: "J", Root: q.Lookup.Root, Number: "0007", Period: claim.Period, Confirmed: true}}
	if err := reserveNumber(ctx, c, q); err == nil {
		t.Fatal("缺首位号主也沿用")
	}
	claim.Subject = q.Lookup.Root
	if err := tryOwner(ctx, c, claim); err != nil {
		t.Fatal(err)
	}
	checkReuse(t, c, q)
}

// checkReuse 核准后本人沿用，换人即使替换传入历史也不能借号。
func checkReuse(t *testing.T, c *ent.Client, q NumberRequest) {
	t.Helper()
	ctx := t.Context()
	if err := reserveNumber(ctx, c, q); err != nil {
		t.Fatal(err)
	}
	if found, err := c.HcmPerNumberHold.Query().Exist(ctx); err != nil || found {
		t.Fatal("旧号占新额", err)
	}
	q.Lookup.Root, q.Lookup.History[0].Root = "other", "other"
	if err := reserveNumber(ctx, c, q); err == nil {
		t.Fatal("冒用他人旧号")
	}
}

// TestPER0031Promote 先退还未发的旧预留，同时依原顺序补给已批等候单。
func TestPER0031Promote(t *testing.T) {
	c, ctx := prepareNumbers(t, 99998), t.Context()
	q := newApplication(1, "ENTRY")
	if err := reserveNumber(ctx, c, q); err != nil {
		t.Fatal(err)
	}
	// 注入两笔已批等候，先验证新单无法插队。
	waiting := seedWaiting(t, c)
	if err := reserveNumber(ctx, c, newApplication(7, "ENTRY")); err == nil {
		t.Fatal("新单挤走旧单")
	}
	// 原额释放后再查先到的那一笔。
	if err := releaseNumber(ctx, c, q, "CANCEL"); err != nil {
		t.Fatal(err)
	}
	checkPromoted(t, c, waiting)
}

// checkPromoted 先到单可重传，后到单仍排队。
func checkPromoted(t *testing.T, c *ent.Client, waiting NumberRequest) {
	t.Helper()
	ctx := t.Context()
	promoted, err := c.HcmPerNumberHold.Query().Where(hcmpernumberhold.State("RESERVED")).Only(ctx)
	if err != nil || promoted.CaseID != waiting.CaseID || promoted.AcceptSeq != 2 {
		t.Fatal("未先补旧单", err)
	}
	if err = reserveNumber(ctx, c, waiting); err != nil {
		t.Fatal("有预留仍被余额拦截", err)
	}
	assertNotIssued(t, c, 99999)
}

// seedWaiting 还原两笔同一时刻的已批待补数量，入职与调入不分先后种类。
func seedWaiting(t *testing.T, c *ent.Client) NumberRequest {
	t.Helper()
	ctx := t.Context()
	s, err := c.HcmPerSeries.Query().Only(ctx)
	if err != nil {
		t.Fatal(err)
	}
	first, second := newApplication(2, "TRANSFER"), newApplication(3, "ENTRY")
	hold := func(q NumberRequest) *ent.HcmPerNumberHoldCreate { return waitingRecord(c, s.ID, q) }

	// 逆序写入，排除主键排序代替受理排队。
	if err = c.HcmPerNumberHold.CreateBulk(hold(second), hold(first)).Exec(ctx); err != nil {
		t.Fatal(err)
	}
	if err = c.HcmPerSeries.UpdateOne(s).SetLastSeq(3).AddVersion(1).Exec(ctx); err != nil {
		t.Fatal(err)
	}
	return first
}

// waitingRecord 仅模拟已核准、尚未取得余额的送审记录。
func waitingRecord(c *ent.Client, series int64, q NumberRequest) *ent.HcmPerNumberHoldCreate {
	return c.HcmPerNumberHold.Create().SetTenantID(1).SetCaseID(q.CaseID).SetRevisionID(q.Revision).
		SetAcceptedAt(q.At).SetAcceptNo(q.AcceptNo).SetAcceptSeq(q.CaseID).SetSeriesID(series).SetGeneration(1).SetState("WAITING")
}
