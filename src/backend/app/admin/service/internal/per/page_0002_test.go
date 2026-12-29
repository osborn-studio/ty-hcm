// 核对单日预览的空位与送审分配。
package per

import (
	"github.com/stretchr/testify/require"
	"go-wind-admin/app/admin/service/internal/orgfacts"
	"testing"
)

// TestPERPage0002Seat 预览既要区分预留和实占，也必须与提交时可分配数量一致。
func TestPERPage0002Seat(t *testing.T) {
	span := orgfacts.Period{From: "2026-12-01", Until: "2026-12-02"}
	q := SeatNeed{Job: "new", Kind: "PRIMARY", Quota: "q", Period: span, FTE: "1"}
	rows := []SeatPart{{Job: "a", Quota: "q", Period: span, Unit: 1}, {Job: "b", Quota: "q", Period: span, Unit: 2}}
	limits := []SeatLimit{{Quota: "q", Period: span, Limit: 3, Version: 1}}
	// 预览后使用原算法申请最后一个名额。
	v, err := q.Balance(limits, rows, rows[1:])
	require.NoError(t, err)
	require.Equal(t, SeatBalance{Limit: 3, Used: 1, Held: 1, Free: 1}, v)
	d, err := PlanSeats([]SeatNeed{q}, limits, rows)
	require.NoError(t, err)
	require.Len(t, d.Add, 1)
	// 预留后再申请无余额。
	q.Job = "again"
	rows = append(rows, d.Add...)
	v, err = q.Balance(limits, rows, rows[1:])
	require.NoError(t, err)
	require.Zero(t, v.Free)
	_, err = PlanSeats([]SeatNeed{q}, limits, rows)
	require.Error(t, err)
}
