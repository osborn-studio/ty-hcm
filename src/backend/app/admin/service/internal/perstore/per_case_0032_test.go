// 按受影响期间核算编制，不创建席位键，不改变原有占用行。
package perstore

import (
	"errors"
	"testing"

	"go-wind-admin/app/admin/service/internal/orgfacts"
	"go-wind-admin/app/admin/service/internal/per"
)

// seatSpan 合成当地日半开区间。
func seatSpan(first, until string) orgfacts.Period {
	return orgfacts.Period{From: first, Until: until}
}

// jobNeed 模拟主岗及同一稳定岗位的开放需求。
func jobNeed() per.SeatNeed {
	return per.SeatNeed{Job: "job", Kind: "PRIMARY", Quota: "q", Period: seatSpan("2026-12-23", ""), FTE: "0"}
}

// seatLimit 核准版本的额度按稳定岗位生效。
func seatLimit(n int32) per.SeatLimit {
	return per.SeatLimit{Quota: "q", Period: seatSpan("2026-01-01", ""), Limit: n, Version: 1}
}

// TestPER0032Zero 零份额仍占一份，缺量不采用，未核准或无连续末段视为无额。
func TestPER0032Zero(t *testing.T) {
	req, limit := jobNeed(), seatLimit(1)
	d, err := per.PlanSeats([]per.SeatNeed{req}, []per.SeatLimit{limit}, nil)
	if err != nil || len(d.Add) != 1 || d.Add[0].Unit != 1 || d.Add[0].Period != req.Period {
		t.Fatalf("零份额漏算 %+v %v", d, err)
	}
	// 开放尾不能凭一天核准件蒙混。
	short := limit
	short.Period.Until = "2026-12-25"
	for _, limits := range [][]per.SeatLimit{nil, {seatLimit(0)}, {short}, {limit, limit}} {
		if _, err = per.PlanSeats([]per.SeatNeed{req}, limits, nil); err == nil {
			t.Fatal("缺段、无额或多版仍占")
		}
	}
	req.FTE = ""
	if _, err = per.PlanSeats([]per.SeatNeed{req}, []per.SeatLimit{limit}, nil); !errors.Is(err, orgfacts.ErrMissing) {
		t.Fatal("缺份额仍采用", err)
	}
}

// TestPER0032Exempt 只有列因的劳务可免占，支援不占独立席位。
func TestPER0032Exempt(t *testing.T) {
	req := jobNeed()
	req.Exempt, req.Reason = true, "核准免占"
	if _, err := per.PlanSeats([]per.SeatNeed{req}, nil, nil); err == nil {
		t.Fatal("全职免占")
	}
	// 劳务符合免占类型后仍须有明确依据。
	req.Labor = true
	assertNoSeat(t, req)
	req.Reason = "  "
	if _, err := per.PlanSeats([]per.SeatNeed{req}, nil, nil); err == nil {
		t.Fatal("缺免占原因")
	}
	req = jobNeed()
	req.Kind, req.Period.Until = "SECONDMENT", "2026-12-24"
	assertNoSeat(t, req)
}

// assertNoSeat 免占并非人为增加一个可释放的单位。
func assertNoSeat(t *testing.T, req per.SeatNeed) {
	t.Helper()
	d, err := per.PlanSeats([]per.SeatNeed{req}, nil, nil)
	if err != nil || len(d.Add)+len(d.Release)+len(d.Keep) != 0 {
		t.Fatal("免占仍产生收放", d, err)
	}
}
