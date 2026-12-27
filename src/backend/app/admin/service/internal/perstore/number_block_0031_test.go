// 真实用尽的处置只提供独立核查结论，不模拟审批或原单关闭。
package perstore

import (
	"testing"
	"time"
)

// blockedNumber 双核已尽，旧尝试已封，员工来过且有出勤交接。
func blockedNumber() NumberBlock {
	r := companyReview()
	r.VerifiedMax = 99999
	lookup := StaffLookup{TenantID: 1, Company: r.Company, Root: "employee", Complete: true, Start: "2026-12-25"}
	access := NumberDisposer{Root: "independent", Authorized: true, Maker: "agent", Proposer: "requester", History: []string{"former"}}
	arrival := NumberAttendance{State: "ARRIVED", At: time.Date(2026, 12, 25, 9, 0, 0, 0, time.UTC), Checkers: []string{"checker"}, Evidence: "visit", Handoff: "handoff"}
	return NumberBlock{Review: r, Lookup: lookup, Disposer: access, Attendance: arrival, Kind: "ENTRY", SeriesState: "EXHAUSTED",
		Stage: "BLOCKED", Current: true, NumberResult: "NOT_APPLIED", WorkResult: "NOT_APPLIED", Sealed: true, DateChange: "CLOSED", ReasonRef: "no-number"}
}

// TestPER0031Attendance 已来不得记为未到，原报到时间和交接依据不可丢。
func TestPER0031Attendance(t *testing.T) {
	b := blockedNumber()
	result, err := b.ReviewClosure()
	if err != nil || !result.ContactHR || !result.Attendance.At.Equal(b.Attendance.At) || result.Attendance.Handoff != "handoff" || result.ReasonRef != "no-number" {
		t.Fatal("未保留实际出勤交接", result, err)
	}
	// 终止的是整份申请。调入双方工作均不改变，未到要有单独证据。
	b.Attendance = NumberAttendance{State: "ABSENT", Evidence: "verified"}
	result, err = b.ReviewClosure()
	if err != nil || result.ContactHR || result.Attendance.State != "ABSENT" {
		t.Fatal(result, err)
	}
	b.Kind = "TRANSFER"
	b.Attendance = NumberAttendance{}
	result, err = b.ReviewClosure()
	if err != nil || !result.KeepSource {
		t.Fatal("调入受阻误停原职", result, err)
	}
}

// TestPER0031NoClosure 身份、依据、独立性、试办结果或到岗时间有一项不明即不准异常处置。
func TestPER0031NoClosure(t *testing.T) {
	rejectBlock(t, []func(*NumberBlock){
		func(b *NumberBlock) { b.Review.VerifiedMax-- }, func(b *NumberBlock) { b.SeriesState = "RECHECK" },
		func(b *NumberBlock) { b.Review.CheckedBy = b.Review.PreparedBy }, func(b *NumberBlock) { b.Lookup.Rehire = true },
		func(b *NumberBlock) { b.Lookup.Company = "other" }, func(b *NumberBlock) { b.Stage = "READY" },
		func(b *NumberBlock) { b.Current = false }, func(b *NumberBlock) { b.Sealed = false },
		func(b *NumberBlock) { b.NumberResult = "UNKNOWN" }, func(b *NumberBlock) { b.WorkResult = "APPLIED" },
		func(b *NumberBlock) { b.DateChange = "PENDING" }, func(b *NumberBlock) { b.ReasonRef = "" },
	})
}

// TestPER0031Independent 本人、历次经办和查验人都不能以新绑定处置。
func TestPER0031Independent(t *testing.T) {
	rejectBlock(t, []func(*NumberBlock){
		func(b *NumberBlock) { b.Disposer.Authorized = false }, func(b *NumberBlock) { b.Disposer.Root = "employee" },
		func(b *NumberBlock) { b.Disposer.Root = "agent" }, func(b *NumberBlock) { b.Disposer.Root = "former" },
		func(b *NumberBlock) { b.Disposer.Root = "requester" }, func(b *NumberBlock) { b.Disposer.Root = "checker" },
		func(b *NumberBlock) { b.Attendance.Handoff = "" }, func(b *NumberBlock) { b.Attendance.State = "ABSENT" },
		func(b *NumberBlock) { b.Attendance.Evidence = "" }, func(b *NumberBlock) { b.Attendance.At = time.Time{} },
	})
}

// rejectBlock 每个场景独立构造，避免前一项失败掩盖下一项。
func rejectBlock(t *testing.T, changes []func(*NumberBlock)) {
	t.Helper()
	for i, change := range changes {
		b := blockedNumber()
		change(&b)
		if _, err := b.ReviewClosure(); err == nil {
			t.Fatalf("仍允许关单，第 %d 项", i+1)
		}
	}
}
