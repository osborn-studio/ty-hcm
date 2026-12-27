// 同一真实人组三行、两套业务账，核查原批引用、子命令与镜像修订。
package perstore

import (
	"strings"
	"testing"
	"time"
)

// proofTrial 两个账套各一份核对修订，组只引用本账套。
func proofTrial() (ImportAttempt, ImportReceipt) {
	ref := ImportRef{Tenant: 1, Book: 2, Batch: 3, Group: 4, Attempt: "本次", Key: strings.Repeat("a", 64), Digest: strings.Repeat("b", 64)}
	a := ImportAttempt{Ref: ref, Unit: ImportGroup{Tenant: 1, Book: 2, Key: ref.Key, Digest: ref.Digest, Prior: "上次"}, Items: map[int]int64{}}
	receipt := ImportReceipt{Ref: ref, State: "ACCEPTED", Case: 102, Revision: 302}
	for i, book := range []int64{2, 3, 3} {
		route := ImportRoute{Row: i + 2, Book: book, Origin: strings.Repeat(string(rune('c'+i)), 64), Prior: int64(i + 1)}
		a.Unit.Lines = append(a.Unit.Lines, route)
		a.Items[route.Row] = int64(i + 20)
		// 模拟本次原单命令与修订的批量联查。
		pair := ImportMirror{Command: book + 200, CommandBook: book, CommandCase: book + 100, Attempt: ref.Attempt, Revision: book + 300, RevisionBook: book, RevisionCase: book + 100, Use: "REVIEW"}
		receipt.Lines = append(receipt.Lines, ImportLink{Ref: ref, Route: route, Item: a.Items[route.Row], Mirror: pair})
	}
	return a, receipt
}

// TestPER0058Receipt 任意行跨账、换批、错件或多修订都不采信整组。
func TestPER0058Receipt(t *testing.T) {
	a, r := proofTrial()
	if err := a.Match(r); err != nil {
		t.Fatal("有效原组", err)
	}
	for i, change := range breakProof() {
		attempt, receipt := proofTrial()
		change(&attempt, &receipt)
		if err := attempt.Match(receipt); err == nil {
			t.Errorf("采信错件 %d", i)
		}
	}
}

// breakProof 逐项破坏一项受理凭据，其余资料保持一致。
func breakProof() []func(*ImportAttempt, *ImportReceipt) {
	return []func(*ImportAttempt, *ImportReceipt){
		func(_ *ImportAttempt, r *ImportReceipt) { r.Lines[0].Ref.Batch++ },
		func(_ *ImportAttempt, r *ImportReceipt) { r.Lines[1].Mirror.CommandBook++ },
		func(_ *ImportAttempt, r *ImportReceipt) { r.Lines[2].Mirror.Revision++ },
		func(_ *ImportAttempt, r *ImportReceipt) { r.Lines[0].Route.Prior++ },
		func(_ *ImportAttempt, r *ImportReceipt) { r.Lines[2].Item = r.Lines[1].Item },
		func(_ *ImportAttempt, r *ImportReceipt) { r.Lines[1].Mirror.RevisionCase++ },
		// 原受理不得借挂其他账套的修订。
		func(_ *ImportAttempt, r *ImportReceipt) { r.Revision = 303 },
		func(a *ImportAttempt, _ *ImportReceipt) { a.Unit.Prior = a.Ref.Attempt },
		func(_ *ImportAttempt, r *ImportReceipt) { r.Lines = r.Lines[:2] },
		func(_ *ImportAttempt, r *ImportReceipt) { r.Lines[1].Mirror.Attempt = "旧次" },
		func(_ *ImportAttempt, r *ImportReceipt) { r.Lines[0].Mirror.Use = "DRAFT" },
	}
}

// TestPER0058HireDraft 新人只认本次原登记对应的草稿。
func TestPER0058HireDraft(t *testing.T) {
	a, r := proofTrial()
	a.Unit.Lines = a.Unit.Lines[:1]
	a.Items = map[int]int64{2: 20}
	a.Unit.Hire = true
	r.Lines = r.Lines[:1]
	if err := a.Match(r); err == nil {
		t.Fatal("借用待核修订")
	}
	r.Lines[0].Mirror.Use = "DRAFT"
	if err := a.Match(r); err != nil {
		t.Fatal("本次草稿", err)
	}
}

// leaseCase 为同一组取不同的时刻和回执。
type leaseCase struct {
	proof ImportReceipt // 原命令核验结论
	now   time.Time     // 当前时刻
	want  string        // 唯一允许的下一步
}

// TestPER0058Lease 过期不代表可以重试，已确认未受理才能续办。
func TestPER0058Lease(t *testing.T) {
	a, receipt := proofTrial()
	at := time.Unix(1800000000, 0)
	lease := ImportLease{State: "PROCESSING", Until: &at, First: at.Add(-time.Hour)}
	empty := ImportReceipt{Ref: a.Ref, State: "VERIFIED_EMPTY"}
	// 同一次核对分别处于租约内、刚到期和上传截止时。
	for _, tc := range []leaseCase{
		{receipt, at.Add(-1), "BUSY"}, {ImportReceipt{}, at, "VERIFY"}, {receipt, at, "ADOPT"},
		{empty, at, "RESUME"}, {empty, at.Add(23 * time.Hour), "READ"}, {receipt, at.Add(23 * time.Hour), "ADOPT"},
	} {
		got, err := lease.Decide(tc.now, a, tc.proof)
		if err != nil || got != tc.want {
			t.Fatal(tc.want, got, err)
		}
	}
	checkEmptyReceipt(t, lease, a, at)
}

// checkEmptyReceipt 原命令归属不对，不能宣称查无结果。
func checkEmptyReceipt(t *testing.T, lease ImportLease, a ImportAttempt, at time.Time) {
	t.Helper()
	empty := ImportReceipt{Ref: a.Ref, State: "VERIFIED_EMPTY"}
	empty.Ref.Group++
	if got, err := lease.Decide(at, a, empty); err == nil || got == "RESUME" {
		t.Fatal("冒用无回执结论")
	}
}

// TestPER0058ExpiredReceive 过期的上传不能因尚未领取而开始。
func TestPER0058ExpiredReceive(t *testing.T) {
	a, _ := proofTrial()
	at := time.Unix(1800000000, 0)
	lease := ImportLease{State: "RECEIVED", First: at.Add(-24 * time.Hour)}
	if got, err := lease.Decide(at, a, ImportReceipt{}); err != nil || got != "READ" {
		t.Fatal("接收已到期", got, err)
	}
}
