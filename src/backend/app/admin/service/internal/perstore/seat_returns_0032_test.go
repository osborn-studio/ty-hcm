// 退回时只退该修订自己的差额，保留原预留、实占和已替代历史。
package perstore

import (
	"slices"
	"testing"

	"go-wind-admin/app/admin/service/internal/data/ent"
)

// TestPER0032Returns 两次退回分别计算，不能释放原单或已转实的占用。
func TestPER0032Returns(t *testing.T) {
	old := &ent.HcmPerSeat{ID: 1, TenantID: 1, RevisionID: 10, Version: 1, State: "HELD"}
	extra := &ent.HcmPerSeat{ID: 2, TenantID: 1, RevisionID: 11, Version: 2, State: "HELD"}
	used := &ent.HcmPerSeat{ID: 3, TenantID: 1, RevisionID: 11, Version: 2, State: "USED"}
	replaced := &ent.HcmPerSeat{ID: 4, TenantID: 1, RevisionID: 11, Version: 2, State: "HELD", SupersededBy: &old.RevisionID}
	rows := []*ent.HcmPerSeat{old, extra, used, replaced}
	got, err := SeatReturns(1, 11, rows)
	if err != nil || !slices.Equal(got, []SeatReturn{{ID: 2, Version: 2}}) {
		t.Fatal(got, err)
	}
	// 已退的不能再退，未知状态须核清。
	extra.State = "RELEASED"
	if got, err = SeatReturns(1, 11, rows); err != nil || len(got) > 0 {
		t.Fatal(got, err)
	}
	extra.State = "UNKNOWN"
	if _, err = SeatReturns(1, 11, rows); err == nil {
		t.Fatal("跳过未知占用")
	}
}
