// 工号核清与实际剩余增占按改期、本单分别处理，不能从全量计划倒推。
package service

import (
	"testing"

	"github.com/stretchr/testify/require"

	"go-wind-admin/app/admin/service/internal/orgfacts"
)

// TestPER0041Exhausted 核准号尽时申请、未写成和已落实后的自动办理均受阻。
func TestPER0041Exhausted(t *testing.T) {
	for _, sample := range []func() (ArrivalCase, ArrivalGrant, ArrivalChange){actualChange, plannedChange} {
		v, g, c := sample()
		v.NumberExhausted = true
		got := c.Propose(v, g)
		require.Equal(t, "BLOCKED", got.Action)
		require.Empty(t, got.Extra)
		v.Change = "UNKNOWN"
		require.Equal(t, "CHECK_RESULTS", c.Propose(v, g).Action)
	}
	// 真实报到已记，即使不能办也不能放回原日。
	for _, p := range []ArrivalProgress{changeProgress(), appliedChange()} {
		p.Current.NumberExhausted = true
		got := p.Decide()
		require.Equal(t, "BLOCKED", got.Action)
		require.Empty(t, got.ReturnExtra)
		require.Equal(t, p.Current.Key, got.Effective)
	}
}

// TestPER0041NumberWait 正在重核的只等待，有本人原号后按原步骤继续。
func TestPER0041NumberWait(t *testing.T) {
	v, g, c := actualChange()
	v.NumberWaiting = true
	require.Equal(t, "WAIT", c.Propose(v, g).Action)
	for _, p := range []ArrivalProgress{changeProgress(), appliedChange()} {
		p.Current.NumberWaiting = true
		require.Equal(t, "WAIT", p.Decide().Action)
		p.Current.NumberWaiting = false
		require.Contains(t, []string{"APPLY_CHANGE", "AUTO_ENTRY"}, p.Decide().Action)
		// 结果未明必须先查，不能直接关整单。
		p.Current.NumberExhausted = true
		p.Current.Execution = "UNKNOWN"
		require.Equal(t, "QUERY_ENTRY", p.Decide().Action)
	}
}

// returnedChange 未写新日已独立核实终止，本次仍有增量待核。
func returnedChange() ArrivalProgress {
	p := changeProgress()
	p.Receipt.State, p.Receipt.Proof, p.Receipt.Decision = "TERMINATED", 45, 46
	return p
}

// TestPER0041PartialHeld 二十四日已退只退二十五日；尚未核清不推测剩余额度。
func TestPER0041PartialHeld(t *testing.T) {
	p := returnedChange()
	p.ExtraHeld = []orgfacts.Period{{From: "2028-02-25", Until: "2028-02-26"}}
	p.HoldsChecked = false
	got := p.Decide()
	require.Equal(t, "QUERY_HOLDS", got.Action)
	require.Empty(t, got.ReturnExtra)
	require.False(t, got.Invalidate)
	// 查清后只给剩余期间，结果不能和输入共用可写数组。
	p.HoldsChecked = true
	got = p.Decide()
	require.Equal(t, p.ExtraHeld, got.ReturnExtra)
	p.ExtraHeld[0].From = "2028-02-24"
	require.Equal(t, "2028-02-25", got.ReturnExtra[0].From)
}

// TestPER0041HoldScope 原单日、提前越界、重叠、倒置或未封口日期均须先核实。
func TestPER0041HoldScope(t *testing.T) {
	for _, parts := range [][]orgfacts.Period{
		{{From: "2028-02-26", Until: "2028-02-27"}}, {{From: "2028-02-23", Until: "2028-02-25"}},
		{{From: "2028-02-24", Until: "2028-02-26"}, {From: "2028-02-25", Until: "2028-02-26"}},
		{{From: "2028-02-25", Until: "2028-02-24"}}, {{From: "2028-02-25"}},
		{{From: "2028-02-24", Until: "2028-02-24"}}, {{From: "2028-02-24", Until: "2028-02-25x"}},
	} {
		p := returnedChange()
		p.ExtraHeld = parts
		got := p.Decide()
		require.Equal(t, "STALE", got.Action)
		require.Empty(t, got.ReturnExtra)
		require.False(t, got.Invalidate)
	}
}

// TestPER0041HoldAdjacent 相邻未退期间分别返回，迟到不应存在提前增占。
func TestPER0041HoldAdjacent(t *testing.T) {
	p := returnedChange()
	first := orgfacts.Period{From: "2028-02-24", Until: "2028-02-25"}
	second := orgfacts.Period{From: first.Until, Until: "2028-02-26"}
	p.ExtraHeld = []orgfacts.Period{second, first}
	require.Equal(t, []orgfacts.Period{first, second}, p.Decide().ReturnExtra)
	// 计划推迟没有须增占的日期，不能退原单期间。
	p.Change.Kind, p.Change.Signed, p.Change.Day = "PLAN", ArrivalInspection{}, "2028-02-27"
	require.Equal(t, "STALE", p.Decide().Action)
	p.ExtraHeld = nil
	require.Empty(t, p.Decide().ReturnExtra)
}
