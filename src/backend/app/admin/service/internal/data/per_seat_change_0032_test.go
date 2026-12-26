// 改期只增日期差额，撤回时保持原预约和号额不动。
package data

import (
	"errors"
	"testing"

	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperseat"
	"go-wind-admin/app/admin/service/internal/orgfacts"
	"go-wind-admin/app/admin/service/internal/perstore"
)

// TestPER0032Carry 同段的其他修订不能自动占用原单成果，沿用须带上核准的版本。
func TestPER0032Carry(t *testing.T) {
	c := seatPool(t)
	ctx, q := t.Context(), newSeatOrder(2)
	q.Jobs[0].Need.Period.From = "2028-02-29"
	if err := holdSeat(ctx, c, q); err != nil {
		t.Fatal(err)
	}
	checkSeatCarry(t, c)
}

// checkSeatCarry 同一稳定段有无旧凭据的对照。
func checkSeatCarry(t *testing.T, c *ent.Client) {
	t.Helper()
	ctx := t.Context()
	old := c.HcmPerSeat.Query().OnlyX(ctx)
	next := newSeatOrder(3)
	next.Number = nil
	next.Jobs[0].Need.Job = old.SegmentNo
	if err := holdSeat(ctx, c, next); !errors.Is(err, orgfacts.ErrConflict) {
		t.Fatal("误用他单", err)
	}
	// 有明确授权的原预留与新修订共同覆盖闰月。
	next.Carry = []perstore.SeatReturn{{ID: old.ID, Version: old.Version}}
	if err := holdSeat(ctx, c, next); err != nil {
		t.Fatal(err)
	}
	checkSeatReturn(t, c, next)
}

// checkSeatReturn 仅退新增片，原号与原有占用都要保留。
func checkSeatReturn(t *testing.T, c *ent.Client, q SeatOrder) {
	t.Helper()
	ctx := t.Context()
	release := SeatRelease{Reason: "WITHDRAW", Proof: "proof", At: seatApplication(3).At}
	repeatSeatReturn(t, c, q, release)
	// 反复退还不改写原释放记录。
	rows := c.HcmPerSeat.Query().Order(ent.Asc(hcmperseat.FieldRevisionID)).AllX(ctx)
	if len(rows) != 2 || rows[0].State != "HELD" || rows[0].RevisionID != 2 || rows[0].Version != 1 {
		t.Fatal("原预约丢失", rows)
	}
	if rows[1].State != "RELEASED" || rows[1].Version != 2 || rows[1].ValidUntil == nil || !rows[1].ValidUntil.Equal(rows[0].ValidFrom) {
		t.Fatal("差额", rows)
	}
	if h := c.HcmPerNumberHold.Query().OnlyX(ctx); h.State != "RESERVED" || h.RevisionID != 2 {
		t.Fatal("退还了原号", h)
	}
	if err := holdSeat(ctx, c, q); !errors.Is(err, orgfacts.ErrConflict) {
		t.Fatal("复活原片", err)
	}
}

// returnSeats 同一外层事务内退号和退席。
func returnSeats(t *testing.T, c *ent.Client, d SeatDocument, r SeatRelease) error {
	t.Helper()
	return staffTransaction(t.Context(), c, func(tx *ent.Tx) error {
		return d.Release(t.Context(), tx, r)
	})
}

// TestPER0031SeatReturn 原单结束必须同时退出预留，重放不争新名额。
func TestPER0031SeatReturn(t *testing.T) {
	c := seatPool(t)
	ctx, q := t.Context(), newSeatOrder(2)
	if err := holdSeat(ctx, c, q); err != nil {
		t.Fatal(err)
	}
	release := SeatRelease{Reason: "RETURN", Proof: "proof", At: q.Number.At}
	if err := returnSeats(t, c, q.Document, release); !errors.Is(err, orgfacts.ErrConflict) {
		t.Fatal("漏退工号", err)
	}
	// 只能退同一修订的未用预留。
	release.Number = q.Number
	repeatSeatReturn(t, c, q, release)
	checkNumberReturned(t, c)
}

// checkNumberReturned 受理记录仅终止，预留总数一起恢复。
func checkNumberReturned(t *testing.T, c *ent.Client) {
	t.Helper()
	ctx := t.Context()
	if h := c.HcmPerNumberHold.Query().OnlyX(ctx); h.State != "RETURNED" {
		t.Fatal(h)
	}
	if n := c.HcmPerSeat.Query().Where(hcmperseat.State("RELEASED")).CountX(ctx); n != 2 {
		t.Fatal(n)
	}
	if err := holdSeat(ctx, c, newSeatOrder(3)); err != nil {
		t.Fatal(err)
	}
}

// TestPER0032Basis 缺期、错岗、跨企业、不同修订，均不得部分登记。
func TestPER0032Basis(t *testing.T) {
	c := seatPool(t)
	for _, change := range invalidSeatOrders() {
		q := newSeatOrder(2)
		change(&q)
		if err := holdSeat(t.Context(), c, q); err == nil {
			t.Fatal("放过错误依据", q)
		}
	}
	// 失败申请不埋占位。
	if c.HcmPerNumberHold.Query().CountX(t.Context()) != 0 || c.HcmPerSeat.Query().CountX(t.Context()) != 0 {
		t.Fatal("部分登记")
	}
}

// TestPER0032Exempt 明确免占仍占号额，不能让另一人拿走末号。
func TestPER0032Exempt(t *testing.T) {
	c := seatPool(t)
	ctx, q := t.Context(), newSeatOrder(2)
	q.Jobs[0].Need.Labor = true
	q.Jobs[0].Need.Exempt = true
	if err := holdSeat(ctx, c, q); err == nil {
		t.Fatal("免占未给原因")
	}
	q.Jobs[0].Need.Reason = "批准免占"
	if err := holdSeat(ctx, c, q); err != nil {
		t.Fatal(err)
	}
	// 新人仍缺工号，全部席位应为空。
	if err := holdSeat(ctx, c, newSeatOrder(3)); err == nil {
		t.Fatal("超发")
	}
	if c.HcmPerNumberHold.Query().CountX(ctx) != 1 || c.HcmPerSeat.Query().CountX(ctx) != 0 {
		t.Fatal("免占错误")
	}
}

// repeatSeatReturn 两次同指令均应成功，避免重复退还。
func repeatSeatReturn(t *testing.T, c *ent.Client, q SeatOrder, r SeatRelease) {
	t.Helper()
	for range 2 {
		if err := returnSeats(t, c, q.Document, r); err != nil {
			t.Fatal(err)
		}
	}
}

// invalidSeatOrders 每次仅破坏一项依据。
func invalidSeatOrders() []func(*SeatOrder) {
	return []func(*SeatOrder){
		func(q *SeatOrder) { q.Jobs[0].Need.Period.From = "2028-01-31" },
		func(q *SeatOrder) { q.Jobs[0].Position = "other" },
		func(q *SeatOrder) { q.Document.BookID = 2 },
		func(q *SeatOrder) { q.Number.Lookup.TenantID = 2 },
		func(q *SeatOrder) { q.Number.Revision = 3 },
		func(q *SeatOrder) { q.Jobs[0].Company = "B" },
	}
}
