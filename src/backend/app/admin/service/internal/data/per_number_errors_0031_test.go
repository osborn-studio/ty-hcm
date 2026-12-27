// 申请校验只返回已知业务分类，不能向调用方泄露实体查询错误。
package data

import (
	"errors"
	"testing"

	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/perstore"
)

// TestPER0031Missing 各类受理依据缺失必须可以区分。
func TestPER0031Missing(t *testing.T) {
	c, ctx := staffDatabase(t), t.Context()
	q := newApplication(1, "ENTRY")
	if err := reserveNumber(ctx, c, q); !errors.Is(err, perstore.ErrSeriesMissing) {
		t.Error("未开序列", err)
	}
	if err := startSeries(t, c, testSeries(t, c, "J", 42)); err != nil {
		t.Fatal(err)
	}
	back := releaseNumber(ctx, c, q, "RETURN")
	x := NumberExecution{Request: q, Phase: "EXECUTING", ApprovedRoot: q.Lookup.Root, Proof: "audit"}
	_, issue := issueNumber(t, c, x, nil)
	// 没有预留的原修订与没查到首位号主必须区分。
	noOwner := missingOwner(t, c, q)
	assertMissing(t, back, issue, noOwner)
}

// assertMissing 实体缺失映射为不同业务错误。
func assertMissing(t *testing.T, back, issue, noOwner error) {
	t.Helper()
	for _, err := range []error{back, issue, noOwner} {
		if err == nil || ent.IsNotFound(err) || errors.Is(err, perstore.ErrSeriesMissing) {
			t.Error("泄露实体错误或误判", err)
		}
	}
	if !errors.Is(back, issue) || errors.Is(back, noOwner) || !errors.Is(back, perstore.ErrNumberHoldMissing) || !errors.Is(noOwner, perstore.ErrStaffOwnerMissing) {
		t.Fatal("未区分预留及号主", back, issue, noOwner)
	}
}

// missingOwner 保留返聘历史而不提供原号主。
func missingOwner(t *testing.T, c *ent.Client, q NumberRequest) error {
	t.Helper()
	claim := archiveClaim()
	q.Lookup.Rehire, q.Lookup.CanRead = true, true
	q.Lookup.History = []perstore.StaffWork{{TenantID: 1, Company: "J", Root: q.Lookup.Root, Number: claim.Number, Period: claim.Period, Confirmed: true}}
	return reserveNumber(t.Context(), c, q)
}

// TestPER0031Waiting 旧单优先不能混同真实用尽、临时无余量或号段改动。
func TestPER0031Waiting(t *testing.T) {
	c, ctx := prepareNumbers(t, 99998), t.Context()
	if err := reserveNumber(ctx, c, newApplication(1, "ENTRY")); err != nil {
		t.Fatal(err)
	}
	waiting := seedWaiting(t, c)
	if err := reserveNumber(ctx, c, waiting); !errors.Is(err, perstore.ErrNumberWaiting) {
		t.Error("未提示原单等候", err)
	}
	err := reserveNumber(ctx, c, newApplication(7, "TRANSFER"))
	if !errors.Is(err, perstore.ErrNumberWaiting) || errors.Is(err, perstore.ErrSeriesChanged) || errors.Is(err, perstore.ErrNumberOverflow) {
		t.Fatal("旧单优先未区分", err)
	}
}

// TestPER0031NoNumber 已核到末号时拒绝新人且不建预留。
func TestPER0031NoNumber(t *testing.T) {
	c := prepareNumbers(t, 99999)
	if err := reserveNumber(t.Context(), c, newApplication(1, "ENTRY")); !errors.Is(err, perstore.ErrNumberOverflow) {
		t.Fatal("真实用尽未分类", err)
	}
	if any, err := c.HcmPerNumberHold.Query().Exist(t.Context()); err != nil || any {
		t.Fatal("用尽仍留额", err)
	}
}
