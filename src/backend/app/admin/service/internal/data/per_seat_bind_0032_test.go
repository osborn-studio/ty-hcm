// 只验证与原段完全一致的多片转实，实际审批和执行由统一事务入口负责。
package data

import (
	"errors"
	"testing"

	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperseat"
	"go-wind-admin/app/admin/service/internal/orgfacts"
)

// seatSegment 按原修订的任职段建立闰月两片预留。
func seatSegment(t *testing.T) (*ent.Client, SeatOrder) {
	t.Helper()
	c, db := seatDatabase(t, 99998)
	seedFollowup(t, db, seatSources)
	seedFollowup(t, db, followupWork)
	q := newSeatOrder(1)
	q.Number = nil
	q.Jobs[0].Need.Job = "segment"
	q.Jobs[0].Need.Period.Until = "2028-03-01"
	if err := holdSeat(t.Context(), c, q); err != nil {
		t.Fatal(err)
	}
	return c, q
}

// TestPER0032Convert 转实重复办理不再加版，其他单据不可直接取用。
func TestPER0032Convert(t *testing.T) {
	c, q := seatSegment(t)
	if err := bindSeat(t, c, newSeatOrder(2).Document, 41); !errors.Is(err, orgfacts.ErrConflict) {
		t.Fatal("跨修订", err)
	}
	if err := bindSeat(t, c, q.Document, 999); !errors.Is(err, orgfacts.ErrConflict) {
		t.Fatal("不存在的段", err)
	}
	// 同一原段必须全部交接，重放仍指原版。
	if err := bindSeat(t, c, q.Document, 41); err != nil {
		t.Fatal(err)
	}
	if err := bindSeat(t, c, q.Document, 41); err != nil {
		t.Fatal(err)
	}
	checkUsedSeats(t, c, q)
}

// checkUsedSeats 两片都应指向同一真实段，不得因取消预留而释放。
func checkUsedSeats(t *testing.T, c *ent.Client, q SeatOrder) {
	t.Helper()
	ctx := t.Context()
	release := SeatRelease{Reason: "CANCEL", Proof: "proof", At: seatApplication(1).At}
	if err := returnSeats(t, c, q.Document, release); !errors.Is(err, orgfacts.ErrConflict) {
		t.Fatal("实占误退", err)
	}
	rows := c.HcmPerSeat.Query().Where(hcmperseat.State("USED"), hcmperseat.SegmentID(41), hcmperseat.Version(2)).AllX(ctx)
	if len(rows) != 2 {
		t.Fatal("应为两片实占", rows)
	}
}

// bindSeat 调用仓储的直接绑定子步骤，不伪造审批。
func bindSeat(t *testing.T, c *ent.Client, d SeatDocument, id int64) error {
	t.Helper()
	return staffTransaction(t.Context(), c, func(tx *ent.Tx) error {
		return d.BindSeats(t.Context(), tx, id)
	})
}

// TestPER0032SeatMismatch 多留一天也不能挂靠现有段，失败只保留预约。
func TestPER0032SeatMismatch(t *testing.T) {
	c, db := seatDatabase(t, 99998)
	seedFollowup(t, db, seatSources)
	seedFollowup(t, db, followupWork)
	q := newSeatOrder(1)
	q.Number = nil
	q.Jobs[0].Need.Job = "segment"
	if err := holdSeat(t.Context(), c, q); err != nil {
		t.Fatal(err)
	}
	// 任职段只有一个月，不能用无界片转实。
	if err := bindSeat(t, c, q.Document, 41); !errors.Is(err, orgfacts.ErrConflict) {
		t.Fatal(err)
	}
	if n := c.HcmPerSeat.Query().Where(hcmperseat.State("HELD")).CountX(t.Context()); n != 2 {
		t.Fatal(n)
	}
}
