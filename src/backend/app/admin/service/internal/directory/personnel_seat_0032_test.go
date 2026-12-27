// 派出段的同一份额允许跨越核准版本，入账缺日、归属改变或持有期越界均不可支援。
package directory

import (
	"testing"
	"time"

	"go-wind-admin/app/admin/service/internal/data/ent"
)

// TestPER0032ParentSlices 两片分别覆盖支援期前后半段，单独一片均不足。
func TestPER0032ParentSlices(t *testing.T) {
	day := time.Date(2028, 2, 28, 0, 0, 0, 0, time.UTC)
	cut, end := day.AddDate(0, 0, 1), day.AddDate(0, 0, 2)
	p := &ent.HcmPerSegment{TenantID: 1, ID: 4, EmploymentID: 2, SegmentNo: "s", ValidFrom: day, QuotaKey: "q", ShareKey: "share", OccupancyKey: "occ"}
	child := &ent.HcmPerSegment{TenantID: 1, EmploymentID: 2, ValidFrom: day, ValidUntil: &end}
	left := ent.HcmPerSeat{TenantID: 1, SegmentID: &p.ID, SegmentNo: "s", QuotaKey: "q", ShareKey: "share", OccupancyKey: "occ", Amount: "1", State: "USED", ValidFrom: day, ValidUntil: &cut}
	right := left
	right.ValidFrom, right.ValidUntil = cut, nil
	rows := []*ent.HcmPerSeat{&left, &right}
	if !validParentSeat(child, p, rows) || validParentSeat(child, p, rows[:1]) {
		t.Fatal("两片未按完整日期覆盖")
	}
	invalidParent0032(t, child, p, rows)
}

// invalidParent0032 不能把不同的份额、重叠片或已替代片拼成完整占用。
func invalidParent0032(t *testing.T, child, p *ent.HcmPerSegment, rows []*ent.HcmPerSeat) {
	t.Helper()
	left, right := rows[0], *rows[1]
	day, end := child.ValidFrom, *child.ValidUntil
	for _, change := range []func(*ent.HcmPerSeat){
		func(r *ent.HcmPerSeat) { r.ShareKey = "other" }, func(r *ent.HcmPerSeat) { r.ValidFrom = end },
		func(r *ent.HcmPerSeat) { r.ValidFrom = day }, func(r *ent.HcmPerSeat) { r.SupersededBy = &p.ID },
	} {
		bad := right
		change(&bad)
		if validParentSeat(child, p, []*ent.HcmPerSeat{left, &bad}) {
			t.Fatal("无效拼接通过")
		}
	}
}
