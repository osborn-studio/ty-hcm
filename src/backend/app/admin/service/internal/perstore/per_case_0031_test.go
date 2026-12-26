// 双人重核用原公司受理时刻和受理序，不给入职或调入额外优先权。
package perstore

import (
	"slices"
	"testing"
	"time"
)

// waitingNumbers 一笔在审、两笔已批，打乱输入并包含同一受理时刻。
func waitingNumbers() []NumberCandidate {
	at := time.Date(2026, 12, 23, 1, 0, 0, 0, time.UTC)
	return []NumberCandidate{
		{CaseID: 2, Revision: 22, AcceptNo: "r2", Seq: 2, At: at, Approved: true},
		{CaseID: 3, Revision: 23, AcceptNo: "r3", Seq: 3, At: at.Add(time.Second)},
		{CaseID: 1, Revision: 21, AcceptNo: "r1", Seq: 1, At: at, Approved: true},
	}
}

// TestPER0031Queue 核准未预留的旧单先补，已批等候、未批退回，旧号不占新额。
func TestPER0031Queue(t *testing.T) {
	r := companyReview()
	r.VerifiedMax = 99998
	rows := waitingNumbers()
	orig := slices.Clone(rows)
	got, err := ReviewNumberQueue(r, rows)
	if err != nil || got.Available != 0 || got.Results[21] != "RESERVED" || got.Results[22] != "WAITING" || got.Results[23] != "RETURNED" {
		t.Fatal(got, err)
	}
	// 核清首单可用本人原号，后单立即得到预留。
	rows[2].Reuse = true
	got, err = ReviewNumberQueue(r, rows)
	if err != nil || got.Results[21] != "REUSE" || got.Results[22] != "RESERVED" || got.Available != 0 {
		t.Fatal(got, err)
	}
	rows[2].Reuse = false
	if !slices.Equal(rows, orig) {
		t.Fatal("篡改原受理依据")
	}
}

// TestPER0031Exhaustion 最大号经重核才算用尽，未批退回，已批受阻，沿原号的不受影响。
func TestPER0031Exhaustion(t *testing.T) {
	r, rows := companyReview(), waitingNumbers()
	r.VerifiedMax = 99999
	rows[2].Reuse = true
	got, err := ReviewNumberQueue(r, rows)
	if err != nil || !got.Exhausted || got.Results[21] != "REUSE" || got.Results[22] != "BLOCKED" || got.Results[23] != "RETURNED" {
		t.Fatal(got, err)
	}
	checkQueueErrors(t, r)
}

// checkQueueErrors 已发下限、同一核准人和在途结果未知均不得解冻。
func checkQueueErrors(t *testing.T, r StaffSeriesReview) {
	t.Helper()
	for _, change := range []func(*StaffSeriesReview, []NumberCandidate){
		func(r *StaffSeriesReview, q []NumberCandidate) { r.CheckedBy = r.PreparedBy },
		func(r *StaffSeriesReview, q []NumberCandidate) { r.PreviousMax = 99999; r.VerifiedMax = 99998 },
		func(r *StaffSeriesReview, q []NumberCandidate) { q[1].Unknown = true },
		func(r *StaffSeriesReview, q []NumberCandidate) { q[1].Seq = q[0].Seq },
		func(r *StaffSeriesReview, q []NumberCandidate) { q[1].AcceptNo = q[0].AcceptNo },
		func(r *StaffSeriesReview, q []NumberCandidate) { q[1].CaseID = q[0].CaseID },
	} {
		// 每轮只改变一个条件，不延续上轮冲突。
		copyReview, q := r, waitingNumbers()
		change(&copyReview, q)
		if d, e := ReviewNumberQueue(copyReview, q); e == nil || len(d.Results) != 0 {
			t.Fatal("不可信队列仍重建")
		}
	}
}
