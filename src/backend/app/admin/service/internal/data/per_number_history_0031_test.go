// 迟到的旧号即使没有撞上眼前一号，也会改变可用余额。
package data

import (
	"testing"

	"go-wind-admin/app/admin/service/internal/data/ent"
)

// TestPER0031LateClaim 认领更高的旧号须在同一事务停收，不能等正式发号时才发现。
func TestPER0031LateClaim(t *testing.T) {
	c, ctx := prepareNumbers(t, 42), t.Context()
	q := archiveClaim()
	q.Number = "J00060"
	if err := tryOwner(ctx, c, q); err != nil {
		t.Fatal(err)
	}
	// 同一公司不能在补录与双核之间继续受理。
	if err := reserveNumber(ctx, c, newApplication(1, "ENTRY")); err == nil {
		t.Fatal("补录后继续收新单")
	}
	s, err := c.HcmPerSeries.Query().Only(ctx)
	if err != nil || s.Generation != 2 || s.State != "FROZEN" {
		t.Fatal("未随补录冻结", err)
	}
}

// TestPER0031Higher 模拟绕过本次认领入口的存量漏记，不能发出低于旧号的新号。
func TestPER0031Higher(t *testing.T) {
	c := prepareNumbers(t, 42)
	x := pendingIssue(t, c)
	legacyOwner(t, c, "J00065")
	got, err := issueNumber(t, c, x, nil)
	if err != nil || !got.Frozen || got.Number != "" {
		t.Fatal("漏查更大旧号", got, err)
	}
	checkFrozen(t, c, x)
}

// TestPER0031OpenHistory 首次建序列也要查库中原号，不能只看报来的历史。
func TestPER0031OpenHistory(t *testing.T) {
	c := staffDatabase(t)
	legacyOwner(t, c, "J00067")
	q := testSeries(t, c, "J", 14)
	if startSeries(t, c, q) == nil {
		t.Fatal("低于原主最大号仍开收")
	}
	q.Review.VerifiedMax = 67
	if err := startSeries(t, c, q); err != nil {
		t.Fatal(err)
	}
}

// legacyOwner 模拟本批前的旧入口留下的首位号主，不触发新认领流程。
func legacyOwner(t *testing.T, c *ent.Client, no string) {
	t.Helper()
	q := archiveClaim()
	q.Number = no
	if _, _, err := q.recordOwner(t.Context(), c.HcmPerStaffOwner); err != nil {
		t.Fatal(err)
	}
}
