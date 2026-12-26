// 从补录冻结到双人重核均在专库核对旧单原始资格与下一可发号。
package data

import (
	"testing"
	"time"

	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/perstore"
)

// reviewedNumbers 为企业锁内回查完毕的合成核号修订。
func reviewedNumbers(t *testing.T, c *ent.Client, maxNo int32, rows []perstore.NumberCandidate) NumberRecheck {
	t.Helper()
	s, err := c.HcmPerSeries.Query().Only(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	rule := perstore.NumberRule{TenantID: 1, PolicyID: s.PolicyID, Series: "staff-no-J", Prefix: "J", Width: 5}
	r := perstore.StaffSeriesReview{Rule: rule, Company: "J", PreparedBy: "staff-config", CheckedBy: "checker", Complete: true, VerifiedMax: maxNo}
	approval := SeriesApproval{Review: r, Revision: s.CheckRevisionID + 1, CheckedAt: newApplication(1, "ENTRY").At.Add(time.Hour)}
	return NumberRecheck{Approval: approval, Generation: s.Generation, Rows: rows}
}

// oldNumber 只从原始受理证据还原时刻、受理序和批准情况。
func oldNumber(q NumberRequest, seq int64) perstore.NumberCandidate {
	return perstore.NumberCandidate{CaseID: q.CaseID, Revision: q.Revision, AcceptNo: q.AcceptNo, At: q.At, Seq: seq, Approved: true}
}

// recheckNumbers 用外层事务处理全部修订，任一不符整体回滚。
func recheckNumbers(t *testing.T, c *ent.Client, q NumberRecheck) (perstore.NumberQueue, error) {
	t.Helper()
	var queue perstore.NumberQueue
	err := staffTransaction(t.Context(), c, func(tx *ent.Tx) error {
		var err error
		queue, err = RecheckStaffSeries(t.Context(), tx, q)
		return err
	})
	return queue, err
}

// TestPER0031Recheck 领回原预留，不借重核回退计数器、跳号或者换单。
func TestPER0031Recheck(t *testing.T) {
	c := prepareNumbers(t, 42)
	x := pendingIssue(t, c)
	claim := archiveClaim()
	claim.Number = "J00048"
	if err := tryOwner(t.Context(), c, claim); err != nil {
		t.Fatal(err)
	}
	q := reviewedNumbers(t, c, 48, []perstore.NumberCandidate{oldNumber(x.Request, 1)})
	checkFailedReview(t, c, q)
	checkFrozen(t, c, x)
	checkResumedIssue(t, c, q, x)
}

// checkResumedIssue 新水位和原预留须同时落下。
func checkResumedIssue(t *testing.T, c *ent.Client, q NumberRecheck, x NumberExecution) {
	t.Helper()
	queue, err := recheckNumbers(t, c, q)
	if err != nil || queue.Results[x.Request.Revision] != "RESERVED" || queue.Available != 99950 {
		t.Fatal("重核未恢复资格", queue, err)
	}
	if _, err = recheckNumbers(t, c, q); err == nil {
		t.Fatal("过期核准再次换代")
	}
	issued, err := issueNumber(t, c, x, nil)
	if err != nil || issued.Number != "J00049" {
		t.Fatal("重核后发号错误", issued, err)
	}
}

// checkFailedReview 有争议的名单即使有原号额度也不能开收。
func checkFailedReview(t *testing.T, c *ent.Client, q NumberRecheck) {
	t.Helper()
	for _, change := range []func(*NumberRecheck){
		func(v *NumberRecheck) { v.Generation-- },
		func(v *NumberRecheck) { v.Approval.Review.CheckedBy = v.Approval.Review.PreparedBy },
		func(v *NumberRecheck) { v.Approval.Review.VerifiedMax-- },
		func(v *NumberRecheck) { v.Rows = nil },
		func(v *NumberRecheck) { v.Rows[0].Unknown = true },
		func(v *NumberRecheck) { v.Rows[0].Seq++ },
		func(v *NumberRecheck) { v.Rows[0].At = v.Rows[0].At.Add(time.Second) },
	} {
		// 每次仅污染一处受理证据，其他条件保持有效。
		bad := q
		bad.Rows = []perstore.NumberCandidate{q.Rows[0]}
		change(&bad)
		if _, err := recheckNumbers(t, c, bad); err == nil {
			t.Fatal("错误解冻")
		}
	}
}

// TestPER0031Legacy 旧库两单已批未留、一单未批，重核余额不足再实际用尽。
func TestPER0031Legacy(t *testing.T) {
	c := prepareNumbers(t, 99)
	claim := archiveClaim()
	claim.Number = "J99998"
	if err := tryOwner(t.Context(), c, claim); err != nil {
		t.Fatal(err)
	}
	// 按同一时刻的原受理序排队，输入故意乱序。
	a, b := newApplication(7, "ENTRY"), newApplication(8, "TRANSFER")
	last := oldNumber(newApplication(9, "ENTRY"), 3)
	last.Approved = false
	q := reviewedNumbers(t, c, 99998, []perstore.NumberCandidate{oldNumber(b, 2), last, oldNumber(a, 1)})
	queue, err := recheckNumbers(t, c, q)
	if err != nil || queue.Results[a.Revision] != "RESERVED" || queue.Results[b.Revision] != "WAITING" || queue.Results[last.Revision] != "RETURNED" {
		t.Fatal("存量重排失序", queue, err)
	}
	checkLegacyHolds(t, c, a, b)
}

// checkLegacyHolds 等候不能提前办理，末号办成后还要双人复核。
func checkLegacyHolds(t *testing.T, c *ent.Client, a, b NumberRequest) {
	t.Helper()
	if reserveNumber(t.Context(), c, b) == nil {
		t.Fatal("临时缺额被当作已有预留")
	}
	x := NumberExecution{Request: a, ApprovedRoot: a.Lookup.Root, Phase: "EXECUTING", Proof: "legacy"}
	got, err := issueNumber(t, c, x, nil)
	if err != nil || got.Number != "J99999" {
		t.Fatal("未按原始资格办成", got, err)
	}
	checkExhausted(t, c, b)
}

// checkExhausted 末号发出后再核尚未办成的已批单。
func checkExhausted(t *testing.T, c *ent.Client, b NumberRequest) {
	t.Helper()
	q := reviewedNumbers(t, c, 99999, []perstore.NumberCandidate{oldNumber(b, 2)})
	queue, err := recheckNumbers(t, c, q)
	if err != nil || !queue.Exhausted || queue.Results[b.Revision] != "BLOCKED" {
		t.Fatal("未核尽余额", queue, err)
	}
	s, err := c.HcmPerSeries.Query().Only(t.Context())
	if err != nil || s.State != "EXHAUSTED" || s.LastSeq != 3 || s.MaxIssued != 99999 {
		t.Fatal("用尽后水位或原受理序错误", err)
	}
}
